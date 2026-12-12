// Package ffessm signs in to the federation's club portal with the club
// account and searches its licence register. Queries, results and tokens are
// personal data: nothing here logs them.
package ffessm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SkYNewZ/sos-vpdive/internal/config"
)

const (
	clientID    = "mon_club_dev" // the portal's public OIDC client, as monclub.ffessm.fr uses it
	scope       = "openid profile api"
	appOrigin   = "https://monclub.ffessm.fr"
	bodyLimit   = 4 << 20
	maxResults  = 10
	minQuery    = 3 // the portal refuses shorter searches
	tokenMargin = time.Minute
	timeout     = 20 * time.Second
	// licenseeType is the search row type that has a licence record.
	licenseeType = "Licencie"
)

var (
	// ErrBadCredentials reports that the identity server refused the club account.
	ErrBadCredentials = errors.New("ffessm: club account refused")
	// ErrQueryTooShort reports a search under three characters.
	ErrQueryTooShort = errors.New("ffessm: query too short")
	// ErrUnexpected reports a response the client does not understand.
	ErrUnexpected = errors.New("ffessm: unexpected response")
)

// Licence is one register entry. The search answers everything needed; the
// holder's contact details take one more call per entry and nothing reads them.
type Licence struct {
	Number     string // A-13-634166
	LastName   string
	FirstName  string
	BirthDate  string // ISO date
	ValidUntil string // ISO date
	Club       string
	Active     bool
	Instructor bool
}

// Client searches the register, signing in again when its token expires.
type Client struct {
	username, password string
	identity, api      string // base URLs
	http               *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// New returns a client, nil when no club account is configured.
func New(cfg *config.FFESSM) *Client {
	if cfg == nil {
		return nil
	}
	return &Client{
		username: cfg.Username, password: cfg.Password,
		identity: "https://keycloak.ffessm.fr/realms/ffessm-production", api: "https://api.ffessm.fr",
		// A redirect must never hand the bearer token to another host.
		http: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// Search finds licences by "last first" or "first last" name, licence
// number or full email address.
func (c *Client) Search(ctx context.Context, query string) ([]Licence, error) {
	query = strings.Join(strings.Fields(query), " ")
	if utf8.RuneCountInString(query) < minQuery {
		return nil, ErrQueryTooShort
	}
	// The name search also matches a full email address: ListByEmail, which
	// the portal's bundle suggests, answers nothing for a known address.
	hits, err := c.byText(ctx, query)
	if words := strings.Fields(query); err == nil && len(hits) == 0 && len(words) == 2 {
		hits, err = c.byText(ctx, words[1]+" "+words[0])
	}
	if err != nil {
		return nil, err
	}
	hits = hits[:min(len(hits), maxResults)]
	licences := make([]Licence, len(hits))
	for i, h := range hits {
		licences[i] = h.licence()
	}
	return licences, nil
}

// hit is one row of the search.
type hit struct {
	ID         string `json:"Id"`
	Type       string `json:"Type"`
	Number     string `json:"NumeroLicence"`
	LastName   string `json:"NomCourt"`
	FirstName  string `json:"Prenom"`
	BirthDate  string `json:"DateDeNaissance"`
	ValidUntil string `json:"DateValiditeLicence"`
	Club       string `json:"NomStructure"`
	Active     bool   `json:"EstActif"`
	Instructor bool   `json:"EstMoniteur"`
}

func (h hit) licence() Licence {
	return Licence{
		Number: h.Number, LastName: h.LastName, FirstName: h.FirstName,
		BirthDate: date(h.BirthDate), ValidUntil: date(h.ValidUntil),
		Club: h.Club, Active: h.Active, Instructor: h.Instructor,
	}
}

// date keeps the day of an ISO date or timestamp.
func date(s string) string {
	day, _, _ := strings.Cut(s, "T")
	return day
}

func (c *Client) byText(ctx context.Context, text string) ([]hit, error) {
	var page struct {
		Items []hit `json:"Items"`
	}
	err := c.call(ctx, "name search", http.MethodPost, "/V1/Utilisateurs/Utilisateur/Search", map[string]any{
		"SearchText": text, "PageIndex": 1, "PageSize": maxResults,
		"FiltreEstActif": 0, "FiltreTypeUtilisateurs": []int{1, 8}, "FiltreMoniteurs": 0,
	}, &page)
	if err != nil {
		return nil, err
	}
	licensees := page.Items[:0]
	for _, h := range page.Items {
		if h.Type == licenseeType { // structures and staff have no licensee record
			licensees = append(licensees, h)
		}
	}
	return licensees, nil
}

// call sends one API request, signing in again once when the token is refused.
// Errors name the call, never its path: a path can carry a licensee's ID.
func (c *Client) call(ctx context.Context, name, method, path string, in, out any) error {
	for retried := false; ; retried = true {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		status, err := c.send(ctx, name, method, path, token, in, out)
		if status == http.StatusUnauthorized && !retried {
			c.forget(token)
			continue
		}
		return err
	}
}

func (c *Client) send(ctx context.Context, name, method, path, token string, in, out any) (status int, err error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return 0, fmt.Errorf("ffessm: encode request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, body)
	if err != nil {
		return 0, fmt.Errorf("ffessm: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", appOrigin)
	req.Header.Set("Referer", appOrigin+"/")
	resp, err := c.http.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok { // its message holds the full URL
			err = ue.Err
		}
		return 0, fmt.Errorf("ffessm: %s: %w", name, err)
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("%w: %s answered %d", ErrUnexpected, name, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, bodyLimit)).Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("%w: %s: %w", ErrUnexpected, name, err)
	}
	return resp.StatusCode, nil
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expiry) {
		return c.token, nil
	}
	token, lifetime, err := c.login(ctx)
	if err != nil {
		return "", err
	}
	c.token, c.expiry = token, time.Now().Add(lifetime-tokenMargin)
	return token, nil
}

func (c *Client) forget(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == token {
		c.token = ""
	}
}

// login uses the direct grant: the FFESSM may turn it off, then ErrUnexpected names "unauthorized_client".
func (c *Client) login(ctx context.Context) (token string, lifetime time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.identity+"/protocol/openid-connect/token", strings.NewReader(url.Values{
		"grant_type": {"password"}, "client_id": {clientID}, "scope": {scope},
		"username": {c.username}, "password": {c.password},
	}.Encode()))
	if err != nil {
		return "", 0, fmt.Errorf("ffessm: build login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok { // its message holds the full URL
			err = ue.Err
		}
		return "", 0, fmt.Errorf("ffessm: login: %w", err)
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	var answer struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"` // error_description is free text: never kept
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, bodyLimit)).Decode(&answer)
	switch {
	case resp.StatusCode == http.StatusOK && decodeErr == nil && answer.AccessToken != "":
		return answer.AccessToken, time.Duration(answer.ExpiresIn) * time.Second, nil
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusBadRequest && answer.Error == "invalid_grant":
		return "", 0, ErrBadCredentials
	}
	return "", 0, fmt.Errorf("%w: token endpoint answered %d %q", ErrUnexpected, resp.StatusCode, answer.Error)
}
