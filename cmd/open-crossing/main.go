// Command open-crossing runs OpenCrossing (crossing.openpak.org), OpenPak's
// catalogue for Animal Crossing: New Horizons Custom Designs, Dream Islands,
// and Happy Home Network showcases.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/openpak/open-crossing/internal/auth"
	"github.com/openpak/open-crossing/internal/erase"
	"github.com/openpak/open-crossing/internal/store"
	"github.com/openpak/open-crossing/internal/syncer"
	"github.com/openpak/open-crossing/internal/upstream"
	"github.com/openpak/open-crossing/internal/web"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envDur(log *slog.Logger, k string, def time.Duration) time.Duration {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		log.Warn("bad duration, using default", "var", k)
		return def
	}
	return d
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	dsn := os.Getenv("OPENCROSSING_DATABASE_URL")
	if dsn == "" {
		return errors.New("OPENCROSSING_DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := openStore(ctx, dsn, log)
	if err != nil {
		return err
	}
	defer st.Close()

	nxKey := os.Getenv("NX_INTERNAL_KEY")
	if nxKey == "" {
		nxKey = os.Getenv("OPENPAK_INTERNAL_KEY")
	}
	up := upstream.New(os.Getenv("NX_BAAS_API_URL"), nxKey)
	sy := &syncer.Syncer{
		Store:    st,
		Client:   up,
		Interval: envDur(log, "OPENCROSSING_SYNC_INTERVAL", 60*time.Second),
		Log:      log,
	}
	go sy.Run(ctx)

	var moderators []string
	for _, id := range strings.Split(os.Getenv("WEBSITE_ADMIN_ACCOUNT_IDS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			moderators = append(moderators, id)
		}
	}

	var blobSrc web.BlobSource
	if up != nil {
		blobSrc = up
	}
	srv, err := web.New(web.Config{
		ModeratorIDs: moderators,
		Store:        st,
		Upstream:     blobSrc,
		Auth: auth.New(auth.Config{
			PublicURL:   os.Getenv("OPENCROSSING_PUBLIC_URL"),
			OpenPakURL:  os.Getenv("OPENCROSSING_WEBSITE_URL"),
			InternalURL: os.Getenv("OPENCROSSING_SSO_URL"),
			Secret:      os.Getenv("SSO_CLIENT_OPENCROSSING_SECRET"),
			SessionKey:  os.Getenv("OPENCROSSING_SESSION_KEY"),
			Log:         log,
		}),
		CSRFSecret: os.Getenv("OPENCROSSING_CSRF_SECRET"),
		PublicURL:  os.Getenv("OPENCROSSING_PUBLIC_URL"),
		WebsiteURL: os.Getenv("OPENCROSSING_WEBSITE_URL"),
		Log:        log,
		SyncStatus: sy.Status,
	})
	if err != nil {
		return err
	}

	hs := &http.Server{
		Addr:              env("OPENCROSSING_HTTP_ADDR", ":20163"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	es := &http.Server{
		Addr:              env("ERASE_ADDR", ":9099"),
		Handler:           (&erase.Service{Store: st, Key: os.Getenv("ACCOUNT_ERASE_KEY"), Log: log}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
		_ = es.Shutdown(sctx)
	}()
	go func() {
		if err := es.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("erase listener", "err", err)
		}
	}()

	log.Info("listening", "addr", hs.Addr, "erase", es.Addr, "upstream", up != nil)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http: %w", err)
	}
	return nil
}

func openStore(ctx context.Context, dsn string, log *slog.Logger) (*store.Store, error) {
	var err error
	for i := 0; i < 30; i++ {
		var st *store.Store
		if st, err = store.Open(ctx, dsn); err == nil {
			return st, nil
		}
		log.Warn("database not ready", "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, err
}
