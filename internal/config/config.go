// Package config reads the deployment configuration from environment
// variables (spec §10). Business content lives in embedded files instead.
package config

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/SkYNewZ/sos-vpdive/internal/admins"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// Env is the deployment environment.
type Env string

// Deployment environments. Development allows running without Turnstile and S3.
const (
	EnvProduction  Env = "production"
	EnvDevelopment Env = "development"
)

// SMTPTLS is the SMTP encryption mode; both encrypt before authenticating.
type SMTPTLS string

// SMTP encryption modes (spec §6).
const (
	SMTPImplicit SMTPTLS = "implicit"
	SMTPStartTLS SMTPTLS = "starttls"
)

// ErrMissing reports a required variable that is unset or empty.
var ErrMissing = errors.New("required variable is missing")

const secretKeySize = 32

// defaultPushHosts are the push services of Chrome, Safari, Firefox and Edge.
// A leading dot accepts any subdomain.
const defaultPushHosts = "fcm.googleapis.com,web.push.apple.com,updates.push.services.mozilla.com,.notify.windows.com"

var (
	// pushoverTokenPattern is the shape of Pushover application tokens.
	pushoverTokenPattern = regexp.MustCompile(`^[A-Za-z0-9]{30}$`)
	// hostPattern is a lowercase DNS name, optionally led by a dot.
	hostPattern = regexp.MustCompile(`^\.?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	// uuidPattern is the shape of an Umami website ID, lowercased.
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// SMTP holds the mail relay settings.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	TLS      SMTPTLS
}

// S3 holds the screenshot storage settings, required in production.
type S3 struct {
	Endpoint        *url.URL
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Region          string
}

// LLM holds the model provider settings (spec §5.4).
type LLM struct {
	BaseURL    *url.URL // the API root; each client appends its endpoint
	APIKey     string
	Model      string
	Timeout    time.Duration // the request leaves without suggestions past it
	DailyLimit int           // model calls per day, Europe/Paris
	Prices     Prices
}

// Prices are a model's prices in micro-dollars per million tokens, for the
// usage journal. Set is false unless both input and output prices are.
type Prices struct {
	Set                   bool
	Input, Output, Cached int64
}

// Assistant holds the committee assistant settings (design 2026-10-08);
// Config.Assistant is nil when it is off. Its provider is independent.
type Assistant struct {
	BaseURL        *url.URL // the API root; the client appends /v1/messages
	APIKey         string
	Model          string
	Thinking       bool
	Effort         Effort // "" leaves the provider's default
	MaxTokens      int    // per model call, reasoning included
	DailyQuestions int    // per committee account and Paris day
	Prices         Prices
}

// Effort is the Messages API output_config.effort: how much the model
// reasons and writes. DeepSeek takes the same values.
type Effort string

// Effort levels, from the cheapest.
const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

// defaultDailyQuestions is ASSISTANT_DAILY_QUESTIONS when unset.
const defaultDailyQuestions = 50

// ASSISTANT_MAX_TOKENS: its defaults, without and with reasoning (reasoning
// takes from max_tokens), and its bounds. The upper one is DeepSeek's largest
// output; the lower one leaves room for some reasoning and an answer.
const (
	defaultMaxTokens      = 8000
	defaultMaxTokensThink = 32000
	minMaxTokens          = 4000
	maxMaxTokens          = 384000
)

// ThinkingOff is the thinking type that turns reasoning off for model:
// Claude Sonnet 5.5 refuses "disabled" and wants "between_tools", which
// DeepSeek refuses.
func ThinkingOff(model string) string {
	if strings.HasPrefix(model, "claude-sonnet-5-5") {
		return "between_tools"
	}
	return "disabled"
}

// VAPID identifies the server to the push services (RFC 8292).
type VAPID struct {
	PrivateKey *ecdsa.PrivateKey
	PublicKey  string // base64url uncompressed point, as browsers take it
	Subject    string // mailto: or https: contact
}

// FFESSM is the club account that searches the federation's licence register.
type FFESSM struct {
	Username string // club number, such as 33830200
	Password string
}

// Umami selects the page-view counter of spec §9.10. A site whose ID is
// empty is not measured.
type Umami struct {
	ScriptURL      *url.URL
	WebsiteID      string // members site
	AdminWebsiteID string // committee site
}

// Origin is the scheme and host serving the script and receiving page views.
func (u *Umami) Origin() string {
	return u.ScriptURL.Scheme + "://" + u.ScriptURL.Host
}

// Config is the validated deployment configuration.
type Config struct {
	Env                Env
	BaseURL            *url.URL
	AdminBaseURL       *url.URL
	VPDiveBaseURL      *url.URL
	SecretKey          []byte
	Port               int
	DataDir            string
	Owner              string // OWNER_USERNAME: the account that manages the others (spec §4.1 as amended)
	TrustedProxies     []netip.Prefix
	LogLevel           slog.Level
	SMTP               SMTP
	MailFrom           *mail.Address
	NotifyEmail        *mail.Address
	S3                 *S3
	TurnstileSiteKey   string
	TurnstileSecretKey string
	MembersMaxAge      time.Duration
	PaymentsMaxAge     time.Duration
	VPayDiveMaxAge     time.Duration
	CalendarMaxAge     time.Duration // age of the latest calendar push before the reminder (lot 8)
	CarnetsMaxAge      time.Duration // age of the latest cards push before the reminder (design 2026-10-09)
	CampaignMaxAge     time.Duration // age of the latest campaign import before the reminder (design 2026-10-20)
	ImportToken        string        // turns on POST /api/imports/{type} (spec §7.6); "" when unset
	AgeWarnAfter       time.Duration // open request shown in orange from this age
	AgeAlertAfter      time.Duration // and in red from this one
	RetentionDays      int           // days a closed request is kept
	FormRateLimit      int           // form submissions per hour and IP address
	Suggest            *LLM          // nil without SUGGEST_API_KEY: no fiche suggestions
	Summary            *LLM          // nil without SUMMARY_API_KEY: no generated summary
	Assistant          *Assistant    // nil unless ASSISTANT_ENABLED with ASSISTANT_API_KEY
	PushoverToken      string        // "" turns Pushover off; each resolver sets a user key on « Notifications »
	VAPID              *VAPID        // nil turns Web Push off
	FFESSM             *FFESSM       // nil turns the licence search off
	MCP                *MCP          // nil unless MCP_ENABLED: no MCP server, no OAuth routes
	PushAllowedHosts   []string      // push services a subscription may point at
	SentryDSN          string        // "" turns Sentry off; always "" in development
	SentryEnvironment  string
	Langfuse           *Langfuse // nil unless LANGFUSE_ENABLED with both keys: no LLM traces
	Umami              *Umami    // nil turns Umami off
	WebMCPOriginTrial  string    // Chrome origin-trial token for the WebMCP form tool; "" sends none
	Warnings           []error   // optional tools turned off by an invalid value
}

// TurnstileEnabled reports whether the anti-bot check is configured.
func (c *Config) TurnstileEnabled() bool {
	return c.TurnstileSiteKey != ""
}

// Load reads and validates every variable. It reports all problems at once,
// each prefixed with the name of its variable.
func Load(getenv func(string) string) (*Config, error) {
	p := &parser{getenv: getenv}
	c := &Config{
		Env:            p.env(),
		SecretKey:      p.secretKey(),
		Port:           p.int("PORT", "8080", 1, 65535),
		DataDir:        p.optional("DATA_DIR", "/data"),
		TrustedProxies: p.prefixes("TRUSTED_PROXIES"),
		LogLevel:       p.level("LOG_LEVEL"),
		SMTP: SMTP{
			Host:     p.required("SMTP_HOST"),
			Port:     p.int("SMTP_PORT", "", 1, 65535),
			Username: p.required("SMTP_USERNAME"),
			Password: p.required("SMTP_PASSWORD"),
			TLS:      p.smtpTLS(),
		},
		MailFrom:           p.address("MAIL_FROM"),
		NotifyEmail:        p.address("NOTIFY_EMAIL"),
		TurnstileSiteKey:   p.optional("TURNSTILE_SITE_KEY", ""),
		TurnstileSecretKey: p.optional("TURNSTILE_SECRET_KEY", ""),
		MembersMaxAge:      p.duration("MEMBERS_MAX_AGE", "336h"),
		PaymentsMaxAge:     p.duration("PAYMENTS_MAX_AGE", "168h"),
		VPayDiveMaxAge:     p.duration("VPAYDIVE_MAX_AGE", "168h"),
		CalendarMaxAge:     p.duration("CALENDAR_MAX_AGE", "48h"),
		CarnetsMaxAge:      p.duration("CARNETS_MAX_AGE", "48h"),
		CampaignMaxAge:     p.duration("CAMPAIGN_MAX_AGE", "48h"),
		AgeWarnAfter:       p.duration("AGE_WARN_AFTER", "48h"),
		AgeAlertAfter:      p.duration("AGE_ALERT_AFTER", "168h"),
		RetentionDays:      p.int("RETENTION_DAYS", "365", 15, 3650),
		FormRateLimit:      p.perHour("FORM_RATE_LIMIT", "20/h", 1, 10000),
		WebMCPOriginTrial:  p.optional("WEBMCP_ORIGIN_TRIAL", ""),
		VPDiveBaseURL:      p.url("VPDIVE_BASE_URL", p.optional("VPDIVE_BASE_URL", "https://plongee-pradet.fr")),
	}
	c.BaseURL = p.url("BASE_URL", p.required("BASE_URL"))
	c.AdminBaseURL = p.url("ADMIN_BASE_URL", p.required("ADMIN_BASE_URL"))
	if c.BaseURL != nil && c.AdminBaseURL != nil && strings.EqualFold(c.BaseURL.Hostname(), c.AdminBaseURL.Hostname()) {
		p.fail("ADMIN_BASE_URL", errors.New("must use another host than BASE_URL"))
	}
	if c.AgeWarnAfter > 0 && c.AgeAlertAfter > 0 && c.AgeAlertAfter <= c.AgeWarnAfter {
		p.fail("AGE_ALERT_AFTER", errors.New("must be longer than AGE_WARN_AFTER"))
	}
	p.turnstile(c)
	c.S3 = p.s3(c.Env)
	c.Suggest = p.llm("SUGGEST", "https://api.openai.com", "gpt-6-luna", "0.10", "0", c.Env)
	c.Summary = p.llm("SUMMARY", "https://api.anthropic.com", "claude-haiku-5-5", "", "", c.Env)
	c.Assistant = p.assistant(c.Env)
	c.PushoverToken = p.pushoverToken()
	c.VAPID = p.vapid()
	c.FFESSM = p.ffessm()
	c.MCP = p.mcp()
	c.PushAllowedHosts = p.hosts("PUSH_ALLOWED_HOSTS", defaultPushHosts)
	c.SentryEnvironment = p.optional("SENTRY_ENVIRONMENT", string(c.Env))
	c.Umami = p.umami(c)
	c.Langfuse = p.langfuse()
	c.ImportToken = p.importToken()
	c.Owner = p.owner(c.Env)
	if c.Env == EnvProduction {
		p.requireHTTPS("BASE_URL", c.BaseURL)
		p.requireHTTPS("ADMIN_BASE_URL", c.AdminBaseURL)
		c.SentryDSN = p.sentryDSN() // Sentry is fully off in development (owner decision)
	}
	if err := errors.Join(p.errs...); err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	c.Warnings = p.warnings
	return c, nil
}

type parser struct {
	getenv   func(string) string
	errs     []error
	warnings []error
}

func (p *parser) fail(name string, err error) {
	p.errs = append(p.errs, fmt.Errorf("%s: %w", name, err))
}

// warn records a value that turns an optional tool off without stopping
// the server.
func (p *parser) warn(name string, err error) {
	p.warnings = append(p.warnings, fmt.Errorf("%s: %w", name, err))
}

func (p *parser) value(name string) string {
	return strings.TrimSpace(p.getenv(name))
}

func (p *parser) required(name string) string {
	v := p.value(name)
	if v == "" {
		p.fail(name, ErrMissing)
	}
	return v
}

func (p *parser) optional(name, def string) string {
	if v := p.value(name); v != "" {
		return v
	}
	return def
}

func (p *parser) env() Env {
	switch e := Env(p.optional("APP_ENV", string(EnvProduction))); e {
	case EnvProduction, EnvDevelopment:
		return e
	default:
		p.fail("APP_ENV", fmt.Errorf("must be %q or %q", EnvProduction, EnvDevelopment))
		return EnvProduction
	}
}

func (p *parser) secretKey() []byte {
	raw := p.required("SECRET_KEY")
	if raw == "" {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != secretKeySize {
		p.fail("SECRET_KEY", errors.New("must be 32 bytes in standard base64 (openssl rand -base64 32)"))
		return nil
	}
	return key
}

func (p *parser) int(name, def string, minimum, maximum int) int {
	raw := p.optional(name, def)
	if raw == "" {
		p.fail(name, ErrMissing)
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minimum || n > maximum {
		p.fail(name, fmt.Errorf("must be an integer between %d and %d", minimum, maximum))
		return 0
	}
	return n
}

// owner reads OWNER_USERNAME, required in production (spec §10 as amended).
func (p *parser) owner(env Env) string {
	v := p.value("OWNER_USERNAME")
	switch {
	case v == "" && env == EnvProduction:
		p.fail("OWNER_USERNAME", ErrMissing)
	case v != "" && !admins.ValidUsername(v):
		p.fail("OWNER_USERNAME", errors.New("must be 1 to 32 characters among a-z, 0-9, '.', '_' and '-', other than '.' and '..'"))
	}
	return v
}

// minImportToken is the shortest IMPORT_TOKEN accepted (spec §10).
const minImportToken = 32

// importToken reads IMPORT_TOKEN, never echoing it in an error.
func (p *parser) importToken() string {
	token := p.value("IMPORT_TOKEN")
	if token != "" && len(token) < minImportToken {
		p.fail("IMPORT_TOKEN", fmt.Errorf("must hold %d characters at least (openssl rand -base64 32)", minImportToken))
		return ""
	}
	return token
}

func (p *parser) duration(name, def string) time.Duration {
	d, err := time.ParseDuration(p.optional(name, def))
	if err != nil || d <= 0 {
		p.fail(name, errors.New("must be a positive Go duration such as 336h"))
		return 0
	}
	return d
}

// perHour reads a rate written "<n>/h", such as 20/h.
func (p *parser) perHour(name, def string, minimum, maximum int) int {
	count, ok := strings.CutSuffix(p.optional(name, def), "/h")
	n, err := strconv.Atoi(strings.TrimSpace(count))
	if !ok || err != nil || n < minimum || n > maximum {
		p.fail(name, fmt.Errorf("must be a rate per hour such as 20/h, between %d/h and %d/h", minimum, maximum))
		return 0
	}
	return n
}

func (p *parser) level(name string) slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(p.optional(name, "info"))); err != nil {
		p.fail(name, errors.New("must be debug, info, warn or error"))
	}
	return l
}

func (p *parser) address(name string) *mail.Address {
	raw := p.required(name)
	if raw == "" {
		return nil
	}
	a, err := mail.ParseAddress(raw)
	if err != nil {
		p.fail(name, errors.New("must be a mail address"))
		return nil
	}
	return a
}

// absolute parses an absolute http(s) URL without query, fragment or user.
func absolute(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	return u, err == nil && (u.Scheme == schemeHTTP || u.Scheme == schemeHTTPS) && u.Host != "" &&
		u.RawQuery == "" && u.Fragment == "" && u.User == nil
}

func (p *parser) url(name, raw string) *url.URL {
	if raw == "" {
		return nil
	}
	u, ok := absolute(raw)
	if !ok || (u.Path != "" && u.Path != "/") {
		p.fail(name, errors.New("must be an absolute http(s) URL without path"))
		return nil
	}
	u.Path = ""
	// Browsers omit a scheme's default port from Origin, which is compared as
	// an exact string.
	defaultPort := map[string]string{schemeHTTP: ":80", schemeHTTPS: ":443"}[u.Scheme]
	u.Host = strings.TrimSuffix(strings.ToLower(u.Host), defaultPort)
	return u
}

// endpoint reads an absolute http(s) URL that may carry a path: a provider
// can serve the Messages API under a prefix, such as /anthropic.
func (p *parser) endpoint(name, raw string) *url.URL {
	u, ok := absolute(raw)
	if !ok {
		p.fail(name, errors.New("must be an absolute http(s) URL without query"))
		return nil
	}
	return u
}

func (p *parser) requireHTTPS(name string, u *url.URL) {
	if u != nil && u.Scheme != schemeHTTPS {
		p.fail(name, errors.New("must use https in production"))
	}
}

func (p *parser) prefixes(name string) []netip.Prefix {
	raw := p.value(name)
	if raw == "" {
		return nil
	}
	var out []netip.Prefix
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if pfx, err := netip.ParsePrefix(part); err == nil {
			out = append(out, pfx.Masked())
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			p.fail(name, fmt.Errorf("%q is neither an address nor a CIDR range", part))
			continue
		}
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out
}

func (p *parser) smtpTLS() SMTPTLS {
	switch m := SMTPTLS(p.optional("SMTP_TLS", string(SMTPImplicit))); m {
	case SMTPImplicit, SMTPStartTLS:
		return m
	default:
		p.fail("SMTP_TLS", fmt.Errorf("must be %q or %q", SMTPImplicit, SMTPStartTLS))
		return SMTPImplicit
	}
}

func (p *parser) turnstile(c *Config) {
	site, secret := c.TurnstileSiteKey != "", c.TurnstileSecretKey != ""
	switch {
	case site && !secret:
		p.fail("TURNSTILE_SECRET_KEY", ErrMissing)
	case secret && !site:
		p.fail("TURNSTILE_SITE_KEY", ErrMissing)
	case !site && c.Env == EnvProduction:
		p.fail("TURNSTILE_SITE_KEY", fmt.Errorf("%w (only APP_ENV=development runs without Turnstile)", ErrMissing))
		p.fail("TURNSTILE_SECRET_KEY", ErrMissing)
	}
}

// llm checks provider variables even without a key, so a typo shows before
// the key is added; without a key the provider is off.
func (p *parser) llm(prefix, base, model, inputPrice, outputPrice string, env Env) *LLM {
	l := &LLM{
		BaseURL:    p.baseURL(prefix+"_BASE_URL", base, env),
		APIKey:     p.value(prefix + "_API_KEY"),
		Model:      p.optional(prefix+"_MODEL", model),
		Timeout:    p.duration(prefix+"_TIMEOUT", "8s"),
		DailyLimit: p.int(prefix+"_DAILY_LIMIT", "200", 1, 100000),
		Prices:     p.prices(prefix, inputPrice, outputPrice),
	}
	if l.Timeout > time.Minute {
		p.fail(prefix+"_TIMEOUT", errors.New("must be 60s at most"))
	}
	if l.APIKey == "" {
		return nil
	}
	return l
}

// assistant reads the committee assistant variables. It is off by default.
// An invalid value warns and keeps its default, but an invalid
// ASSISTANT_BASE_URL stops the start, as other provider URLs do; an assistant
// without ASSISTANT_API_KEY warns and stays off, like the other optional tools.
func (p *parser) assistant(env Env) *Assistant {
	if !p.flag("ASSISTANT_ENABLED", false) {
		return nil
	}
	a := &Assistant{
		BaseURL: p.baseURL("ASSISTANT_BASE_URL", "https://api.anthropic.com", env),
		APIKey:  p.value("ASSISTANT_API_KEY"),
		Model:   p.optional("ASSISTANT_MODEL", "claude-sonnet-5-5"),
	}
	if a.APIKey == "" {
		p.warn("ASSISTANT_ENABLED", errors.New("needs ASSISTANT_API_KEY: the assistant is off"))
		return nil
	}
	a.Thinking = p.flag("ASSISTANT_THINKING", true) // the benchmark's best answers
	a.Effort = p.effort("ASSISTANT_EFFORT", a.Thinking)
	maxTokens := defaultMaxTokens
	if a.Thinking {
		maxTokens = defaultMaxTokensThink
	}
	a.MaxTokens = p.optionalInt("ASSISTANT_MAX_TOKENS", maxTokens, minMaxTokens, maxMaxTokens)
	a.DailyQuestions = p.optionalInt("ASSISTANT_DAILY_QUESTIONS", defaultDailyQuestions, 1, 10000)
	a.Prices = p.prices("ASSISTANT", "", "")
	if cached, set := p.price("ASSISTANT_PRICE_CACHED", ""); set {
		a.Prices.Cached = cached
	}
	return a
}

// baseURL reads the API root of a model provider;
// the key goes there, so production wants https.
func (p *parser) baseURL(name, fallback string, env Env) *url.URL {
	u := p.endpoint(name, p.optional(name, fallback))
	if env == EnvProduction {
		p.requireHTTPS(name, u)
	}
	return u
}

// effort reads an optional effort level: "" when unset, and when invalid
// with a warning. Without thinking, xhigh and max are dropped with a
// warning too: Claude Sonnet 5.5 refuses them then.
func (p *parser) effort(name string, thinking bool) Effort {
	levels := []Effort{EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax}
	switch e := Effort(p.value(name)); {
	case e == "":
		return ""
	case !slices.Contains(levels, e):
		p.warn(name, fmt.Errorf("must be one of %v: ignored", levels))
	case !thinking && (e == EffortXHigh || e == EffortMax):
		p.warn(name, errors.New("xhigh and max need ASSISTANT_THINKING=true: ignored"))
	default:
		return e
	}
	return ""
}

// flag reads an optional boolean: def when unset, and when invalid with a
// warning.
func (p *parser) flag(name string, def bool) bool {
	raw := p.value(name)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		p.warn(name, errors.New("must be true or false: ignored"))
		return def
	}
	return v
}

// optionalInt reads an optional integer between minimum and maximum: def
// when unset, and when invalid with a warning.
func (p *parser) optionalInt(name string, def, minimum, maximum int) int {
	raw := p.value(name)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minimum || n > maximum {
		p.warn(name, fmt.Errorf("must be an integer between %d and %d: %d kept", minimum, maximum, def))
		return def
	}
	return n
}

// prices reads prefix_PRICE_INPUT and prefix_PRICE_OUTPUT; a cache read
// costs the input price.
func (p *parser) prices(prefix, inputDefault, outputDefault string) Prices {
	input, inputSet := p.price(prefix+"_PRICE_INPUT", inputDefault)
	output, outputSet := p.price(prefix+"_PRICE_OUTPUT", outputDefault)
	return Prices{Set: inputSet && outputSet, Input: input, Output: output, Cached: input}
}

// price reads an optional price in dollars per million tokens, a comma
// accepted, as micro-dollars. set is false when unset or invalid.
func (p *parser) price(name, fallback string) (micro int64, set bool) {
	raw := p.optional(name, fallback)
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.Replace(raw, ",", ".", 1), 64)
	if err != nil || math.IsNaN(v) || v < 0 || v > 1000 {
		p.warn(name, errors.New("must be a price in dollars per million tokens, such as 0.3: costs are not shown"))
		return 0, false
	}
	return int64(math.Round(v * 1e6)), true
}

func (p *parser) s3(env Env) *S3 {
	names := []string{"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"}
	anySet := false
	for _, n := range names {
		anySet = anySet || p.value(n) != ""
	}
	if !anySet && env != EnvProduction {
		return nil
	}
	return &S3{
		Endpoint:        p.url("S3_ENDPOINT", p.required("S3_ENDPOINT")),
		Bucket:          p.required("S3_BUCKET"),
		AccessKeyID:     p.required("S3_ACCESS_KEY_ID"),
		SecretAccessKey: p.required("S3_SECRET_ACCESS_KEY"),
		Region:          p.optional("S3_REGION", "auto"),
	}
}

func (p *parser) pushoverToken() string {
	token := p.value("PUSHOVER_APP_TOKEN")
	if token != "" && !pushoverTokenPattern.MatchString(token) {
		p.fail("PUSHOVER_APP_TOKEN", errors.New("must be the 30 letters and digits of a Pushover application token"))
		return ""
	}
	return token
}

// MCP is the committee's read-only MCP server and the OAuth routes that
// protect it.
type MCP struct {
	// ClientHosts are the hosts an OAuth client may publish its client id
	// document on: the server fetches documents from them only.
	ClientHosts []string
}

// defaultMCPClientHosts are the hosts of Claude's and ChatGPT's client id
// documents.
const defaultMCPClientHosts = "claude.ai,chatgpt.com"

// mcp reads the MCP server's switch, off unless MCP_ENABLED is true.
func (p *parser) mcp() *MCP {
	if !p.flag("MCP_ENABLED", false) {
		return nil
	}
	return &MCP{ClientHosts: p.hosts("MCP_CLIENT_HOSTS", defaultMCPClientHosts)}
}

// ffessm reads the club account: both variables, or none.
func (p *parser) ffessm() *FFESSM {
	if p.value("FFESSM_USERNAME")+p.value("FFESSM_PASSWORD") == "" {
		return nil
	}
	username, password := p.required("FFESSM_USERNAME"), p.required("FFESSM_PASSWORD")
	if username == "" || password == "" {
		return nil
	}
	return &FFESSM{Username: username, Password: password}
}

// vapid reads the three VAPID variables: all of them, or none (spec §10).
func (p *parser) vapid() *VAPID {
	if p.value("VAPID_PUBLIC_KEY")+p.value("VAPID_PRIVATE_KEY")+p.value("VAPID_SUBJECT") == "" {
		return nil
	}
	public, private, subject := p.required("VAPID_PUBLIC_KEY"), p.required("VAPID_PRIVATE_KEY"), p.required("VAPID_SUBJECT")
	if public == "" || private == "" || subject == "" {
		return nil
	}
	v := &VAPID{Subject: p.vapidSubject(subject)}
	var want []byte
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(private, "="))
	if err == nil {
		v.PrivateKey, err = ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	}
	if err == nil {
		want, err = v.PrivateKey.PublicKey.Bytes()
	}
	if err != nil {
		p.fail("VAPID_PRIVATE_KEY", errors.New("must be a P-256 private key in base64url (sos-vpdive vapid-keys)"))
		return nil
	}
	got, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(public, "="))
	if err != nil || !bytes.Equal(got, want) {
		p.fail("VAPID_PUBLIC_KEY", errors.New("must be the public key of VAPID_PRIVATE_KEY (sos-vpdive vapid-keys)"))
		return nil
	}
	v.PublicKey = base64.RawURLEncoding.EncodeToString(want)
	if v.Subject == "" {
		return nil
	}
	return v
}

// vapidSubject accepts a mailto: address or an https: URL (RFC 8292). The
// address is bare: Apple refuses a token whose subject reads
// mailto:<club@example.org> (403 BadJwtToken).
func (p *parser) vapidSubject(raw string) string {
	if addr, ok := strings.CutPrefix(raw, "mailto:"); ok {
		if a, err := mail.ParseAddress(addr); err == nil && a.Address == addr {
			return raw
		}
	} else if u, ok := absolute(raw); ok && u.Scheme == schemeHTTPS {
		return raw
	}
	p.fail("VAPID_SUBJECT", errors.New("must be a mailto: address or an https: URL"))
	return ""
}

// hosts reads a comma-separated list of host names.
func (p *parser) hosts(name, def string) []string {
	var out []string
	for part := range strings.SplitSeq(p.optional(name, def), ",") {
		h := strings.ToLower(strings.TrimSpace(part))
		if h == "" {
			continue
		}
		if !hostPattern.MatchString(h) {
			p.fail(name, fmt.Errorf("%q is not a host name", h))
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		p.fail(name, errors.New("must name at least one host"))
	}
	return out
}

// umami reads the optional page-view counter. An invalid value turns it off,
// or leaves one site unmeasured, with a warning: the service runs fine
// without it (owner decision, 2026-10-06).
func (p *parser) umami(c *Config) *Umami {
	raw := p.value("UMAMI_SCRIPT_URL")
	if raw == "" {
		return nil
	}
	u, ok := absolute(raw)
	if !ok || u.Path == "" || u.Path == "/" || (c.Env == EnvProduction && u.Scheme != schemeHTTPS) {
		p.warn("UMAMI_SCRIPT_URL", errors.New("must be the absolute URL of the script, https in production: Umami is off"))
		return nil
	}
	// Referrer-Policy same-origin sends the full address, a tracking token
	// included, to the site's own origin: Umami must live elsewhere.
	u.Host = strings.TrimSuffix(strings.ToLower(u.Host), map[string]string{schemeHTTP: ":80", schemeHTTPS: ":443"}[u.Scheme])
	for _, site := range []*url.URL{c.BaseURL, c.AdminBaseURL} {
		if site != nil && site.Scheme == u.Scheme && site.Host == u.Host {
			p.warn("UMAMI_SCRIPT_URL", errors.New("must be on another origin than both sites, which send it their full addresses: Umami is off"))
			return nil
		}
	}
	m := &Umami{
		ScriptURL:      u,
		WebsiteID:      p.websiteID("UMAMI_WEBSITE_ID"),
		AdminWebsiteID: p.websiteID("UMAMI_ADMIN_WEBSITE_ID"),
	}
	if m.WebsiteID == "" && m.AdminWebsiteID == "" {
		p.warn("UMAMI_SCRIPT_URL", errors.New("set without a valid website ID: Umami is off"))
		return nil
	}
	return m
}

// Langfuse receives the LLM spans over OTLP (design 2026-12-13).
type Langfuse struct {
	BaseURL   *url.URL
	PublicKey string // sent as the project id: Langfuse shows it without a pk-lf- prefix
	SecretKey string
}

// TracesURL is Langfuse's OTLP/HTTP traces endpoint.
func (l *Langfuse) TracesURL() string {
	return l.BaseURL.JoinPath("api", "public", "otel", "v1", "traces").String()
}

// langfuse reads the optional Langfuse project. Like Sentry, a missing key
// or an unusable URL turns it off with a warning: a telemetry typo never
// stops the desk.
func (p *parser) langfuse() *Langfuse {
	if !p.flag("LANGFUSE_ENABLED", false) {
		return nil
	}
	u, ok := absolute(p.optional("LANGFUSE_BASE_URL", "https://cloud.langfuse.com"))
	if !ok || u.Scheme != schemeHTTPS {
		p.warn("LANGFUSE_BASE_URL", errors.New("must be an absolute https URL: Langfuse is off"))
		return nil
	}
	l := &Langfuse{BaseURL: u, PublicKey: p.value("LANGFUSE_PUBLIC_KEY"), SecretKey: p.value("LANGFUSE_SECRET_KEY")}
	if l.PublicKey == "" || l.SecretKey == "" {
		p.warn("LANGFUSE_ENABLED", errors.New("needs LANGFUSE_PUBLIC_KEY and LANGFUSE_SECRET_KEY: Langfuse is off"))
		return nil
	}
	return l
}

// sentryDSN reads the optional Sentry DSN. An invalid one turns Sentry off
// with a warning, like the other optional tools.
func (p *parser) sentryDSN() string {
	dsn := p.value("SENTRY_DSN")
	if dsn == "" {
		return ""
	}
	if _, err := sentry.NewDsn(dsn); err != nil {
		p.warn("SENTRY_DSN", fmt.Errorf("must be a valid DSN, Sentry is off: %w", err))
		return ""
	}
	return dsn
}

func (p *parser) websiteID(name string) string {
	id := strings.ToLower(p.value(name))
	if id != "" && !uuidPattern.MatchString(id) {
		p.warn(name, errors.New("must be a UUID: this site is not measured"))
		return ""
	}
	return id
}
