package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"

	sosvpdive "github.com/SkYNewZ/sos-vpdive"
	"github.com/SkYNewZ/sos-vpdive/internal/admins"
	"github.com/SkYNewZ/sos-vpdive/internal/blobs"
	"github.com/SkYNewZ/sos-vpdive/internal/calendar"
	"github.com/SkYNewZ/sos-vpdive/internal/campaign"
	"github.com/SkYNewZ/sos-vpdive/internal/carnets"
	"github.com/SkYNewZ/sos-vpdive/internal/config"
	"github.com/SkYNewZ/sos-vpdive/internal/mail"
	"github.com/SkYNewZ/sos-vpdive/internal/members"
	"github.com/SkYNewZ/sos-vpdive/internal/payments"
	"github.com/SkYNewZ/sos-vpdive/internal/push"
	"github.com/SkYNewZ/sos-vpdive/internal/secure"
	"github.com/SkYNewZ/sos-vpdive/internal/store"
	"github.com/SkYNewZ/sos-vpdive/internal/telemetry"
	"github.com/SkYNewZ/sos-vpdive/internal/tickets"
	"github.com/SkYNewZ/sos-vpdive/internal/web"
)

const (
	tracerName           = "github.com/SkYNewZ/sos-vpdive/cmd/sos-vpdive"
	accountsPollInterval = 10 * time.Second
	purgeInterval        = 24 * time.Hour
	shutdownTimeout      = 30 * time.Second
	avatarsDir           = "avatars" // account photos, under DATA_DIR
)

// app is what serve runs. setup builds it without listening, so that tests
// can check every startup refusal.
type app struct {
	logger   *slog.Logger
	db       *sql.DB
	admins   *admins.Registry
	members  *members.Store
	payments *payments.Store
	mollie   *payments.MollieStore
	calendar *calendar.Store
	carnets  *carnets.Store
	campaign *campaign.Store
	tickets  *tickets.Store
	outbox   *mail.Outbox
	senders  mail.Router // one sender per configured channel
	push     *push.Store
	broker   *web.Broker
	web      *web.Server
}

// setup opens the database, refuses a SECRET_KEY that does not match it,
// loads the accounts, the content files and the fiches, releases the requests of
// accounts removed while the service was stopped, builds the web server and
// revokes the sessions of accounts that changed meanwhile.
func setup(ctx context.Context, cfg *config.Config, logger *slog.Logger) (*app, error) {
	keys, err := secure.NewKeys(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	if err := ensureDataDir(cfg); err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, filepath.Join(cfg.DataDir, store.FileName))
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*app, error) { return nil, errors.Join(err, db.Close()) }
	if err := store.CheckKey(ctx, db, keys); err != nil {
		return fail(fmt.Errorf("refusing to start: %w", err))
	}
	registry, err := admins.Open(ctx, db, keys, filepath.Join(cfg.DataDir, avatarsDir), logger, time.Now)
	if err != nil {
		return fail(err)
	}
	if cfg.Owner != "" {
		if _, ok := registry.Get(cfg.Owner); !ok {
			logger.WarnContext(ctx, "owner account missing: create it with reset-password -name NAME -role ROLE and the OWNER_USERNAME value")
		}
	}
	catalog, err := tickets.LoadCatalog(sosvpdive.Content)
	if err != nil {
		return fail(err)
	}
	base, err := web.LoadKB(sosvpdive.Content, catalog)
	if err != nil {
		return fail(err)
	}
	for _, w := range base.Warnings() {
		logger.WarnContext(ctx, "fiche to complete", "fiche", w)
	}
	captures, err := blobs.New(cfg)
	if err != nil {
		return fail(err)
	}
	memberStore := members.NewStore(db, keys, time.Now)
	paymentStore := payments.NewStore(db, keys, time.Now)
	mollieStore := payments.NewMollieStore(db, keys, time.Now)
	calendarStore := calendar.NewStore(db, keys, time.Now)
	carnetStore := carnets.NewStore(db, keys, time.Now)
	campaignStore := campaign.NewStore(db, keys, time.Now)
	outbox := mail.NewOutbox(db, keys, time.Now)
	pushStore := push.NewStore(db, keys, time.Now)
	var (
		webPush  *push.WebPush
		pushTest func(context.Context, []byte) error
	)
	if cfg.VAPID != nil {
		webPush = push.NewWebPush(push.NewClient(cfg.VAPID, cfg.PushAllowedHosts, time.Now), pushStore, logger)
		pushTest = webPush.Test
	}
	senders, alerts := alertSenders(cfg, registry, webPush, logger)
	broker := web.NewBroker()
	ticketStore := tickets.NewStore(tickets.Deps{
		DB: db, Keys: keys, Catalog: catalog, Members: memberStore, Payments: paymentStore, Mollie: mollieStore, Calendar: calendarStore, Carnets: carnetStore,
		Campaign: campaignStore, Outbox: outbox,
		Blobs: captures, Account: registry.Get, BaseURL: cfg.BaseURL, AdminBaseURL: cfg.AdminBaseURL,
		ClubEmail: cfg.NotifyEmail.Address, Alerts: alerts, RetentionDays: cfg.RetentionDays,
		CampaignMaxAge: cfg.CampaignMaxAge, Now: time.Now, Logger: logger, OnChange: broker.Publish,
	})
	a := &app{
		logger: logger, db: db, admins: registry, members: memberStore, payments: paymentStore, mollie: mollieStore, calendar: calendarStore, carnets: carnetStore,
		campaign: campaignStore, tickets: ticketStore, outbox: outbox,
		senders: senders, push: pushStore, broker: broker,
	}
	if err := ticketStore.ReleaseMissing(ctx, registry.Has); err != nil {
		return fail(fmt.Errorf("release requests of removed accounts: %w", err))
	}
	var turnstile *web.Turnstile
	if cfg.TurnstileEnabled() {
		turnstile = web.NewTurnstile(cfg.TurnstileSiteKey, cfg.TurnstileSecretKey, "")
	}
	a.web, err = web.New(web.Deps{
		Config: cfg, DB: db, Keys: keys, Members: memberStore, Payments: paymentStore, Mollie: mollieStore, Calendar: calendarStore, Carnets: carnetStore,
		Campaign: campaignStore, Admins: registry,
		Content: sosvpdive.Content, Logger: logger, Now: time.Now, Turnstile: turnstile,
		Tickets: ticketStore, Outbox: outbox, Push: pushStore, PushTest: pushTest, Broker: broker, KB: base,
	})
	if err != nil {
		return fail(err)
	}
	if err := a.web.RevokeStale(ctx); err != nil {
		return fail(fmt.Errorf("revoke sessions of accounts changed while stopped: %w", err))
	}
	registry.OnChange = a.web.AccountsChanged
	return a, nil
}

// alertSenders returns the outbox senders and the alert channels that the
// configuration turns on: the mail always, Pushover with its token, Web Push
// with the VAPID keys, built by the caller as webPush (spec §6, §9.6).
func alertSenders(cfg *config.Config, registry *admins.Registry, webPush *push.WebPush, logger *slog.Logger) (mail.Router, []mail.Channel) {
	senders := mail.Router{mail.ChannelEmail: mail.NewSMTP(cfg.SMTP, cfg.MailFrom)}
	var alerts []mail.Channel
	if cfg.PushoverToken != "" {
		senders[mail.ChannelPushover] = push.NewPushover(cfg.PushoverToken, cfg.AdminBaseURL, registry.Accounts, logger)
		alerts = append(alerts, mail.ChannelPushover)
	}
	if webPush != nil {
		senders[mail.ChannelWebPush] = webPush
		alerts = append(alerts, mail.ChannelWebPush)
	}
	return senders, alerts
}

// validateKB runs the checks of the start on the fiches, without the
// environment, and lists the marks left to fill in. CI runs it.
func validateKB(stdout io.Writer) error {
	catalog, err := tickets.LoadCatalog(sosvpdive.Content)
	if err != nil {
		return err
	}
	base, err := web.LoadKB(sosvpdive.Content, catalog)
	if err != nil {
		return err
	}
	for _, w := range base.Warnings() {
		if _, err := fmt.Fprintln(stdout, "warning:", w); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(stdout, "%d fiches are valid\n", len(base.Fiches))
	return err
}

// serve runs until SIGTERM, SIGINT or ctx ends, then finishes the requests in
// flight (spec §9.2).
func serve(ctx context.Context, getenv func(string) string, stdout io.Writer) (err error) {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := telemetry.NewLogger(stdout, cfg.LogLevel)
	for _, w := range cfg.Warnings {
		logger.WarnContext(ctx, "configuration ignored", "error", w)
	}
	logger, shutdownTraces, err := telemetry.Setup(ctx, logger, telemetry.SentryOptions{
		DSN: cfg.SentryDSN, Environment: cfg.SentryEnvironment, Release: version,
	}, langfuseOptions(cfg))
	if err != nil {
		return err
	}
	a, err := setup(ctx, cfg, logger)
	if err != nil {
		return errors.Join(err, shutdownTraces(context.WithoutCancel(ctx)))
	}

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, os.Interrupt)
	defer stop()
	var jobs sync.WaitGroup
	jobs.Go(func() { a.admins.Watch(ctx, accountsPollInterval) })
	jobs.Go(func() { a.runPurges(ctx) })
	jobs.Go(func() { a.outbox.Run(ctx, a.senders, logger) })

	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Port),
		Handler:           a.web,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	// Shutdown waits for idle connections: live board streams never are.
	httpServer.RegisterOnShutdown(a.broker.Close)
	listenErr := make(chan error, 1)
	go func() { listenErr <- httpServer.ListenAndServe() }()
	logger.InfoContext(ctx, "listening", "port", cfg.Port, "env", string(cfg.Env), "version", version)

	select {
	case err := <-listenErr:
		stop()
		jobs.Wait()
		a.web.WaitAssistantTitles()
		return errors.Join(fmt.Errorf("http server: %w", err), a.db.Close(), shutdownTraces(context.WithoutCancel(ctx)))
	case <-ctx.Done():
	}
	detached := context.WithoutCancel(ctx) // ctx is done: shutdown needs a live one
	logger.InfoContext(detached, "shutting down")
	shutdownCtx, cancel := context.WithTimeout(detached, shutdownTimeout)
	defer cancel()
	shutdownErr := httpServer.Shutdown(shutdownCtx)
	jobs.Wait()
	a.web.WaitAssistantTitles()
	return errors.Join(shutdownErr, shutdownTraces(shutdownCtx), a.db.Close())
}

// runPurges applies the retention rules at startup, then daily (spec §8.3).
func (a *app) runPurges(ctx context.Context) {
	ticker := time.NewTicker(purgeInterval)
	defer ticker.Stop()
	for {
		a.purge(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// purge applies the retention rules of spec §8.3, removes orphan screenshots
// and alerts the committee about imports past their maximum age (§7.6).
func (a *app) purge(ctx context.Context) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "job.purge")
	defer span.End()
	steps := []struct {
		code string
		run  func(context.Context) error
	}{
		{"purge_sessions", a.web.Purge},
		{"purge_members", a.members.Purge},
		{"purge_payments", a.payments.Purge},
		{"purge_mollie", a.mollie.Purge},
		{"purge_calendar", a.calendar.Purge},
		{"purge_carnets", a.carnets.Purge},
		{"purge_campaign", a.campaign.Purge},
		{"alert_stale_imports", a.web.AlertStaleImports},
		{"purge_tickets", a.tickets.Purge},
		{"purge_outbox", a.outbox.Purge},
		{"purge_push", a.push.Purge},
		{"sweep_captures", a.tickets.SweepOrphans},
	}
	for _, step := range steps {
		if err := step.run(ctx); err != nil && ctx.Err() == nil {
			telemetry.Fail(span, step.code)
			a.logger.ErrorContext(ctx, "purge", "step", step.code, "error", err)
		}
	}
}

func langfuseOptions(cfg *config.Config) telemetry.LangfuseOptions {
	if cfg.Langfuse == nil {
		return telemetry.LangfuseOptions{}
	}
	return telemetry.LangfuseOptions{
		Endpoint: cfg.Langfuse.TracesURL(), PublicKey: cfg.Langfuse.PublicKey, SecretKey: cfg.Langfuse.SecretKey,
		Environment: cfg.SentryEnvironment,
	}
}
