// Package syncer copies published ACNH catalogue entries from nx-baas into
// OpenCrossing's PostgreSQL store on a fixed cadence.
package syncer

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/openpak/open-crossing/internal/model"
)

// Store is the subset of store.Store required by Syncer.
type Store interface {
	ReplaceAll(ctx context.Context, items []model.Item) (int, error)
}

// Source is the upstream catalogue reader implemented by *upstream.Client.
type Source interface {
	Catalog(ctx context.Context) ([]model.Item, error)
}

// Status reports the latest sync state for /healthz and UI staleness banners.
type Status struct {
	Configured bool      `json:"configured"`
	LastOK     time.Time `json:"last_ok,omitzero"`
	Stale      bool      `json:"stale"`
	LastError  string    `json:"last_error,omitempty"`
}

// Delayed reports whether sync has never succeeded, errored, or fallen behind.
func (st Status) Delayed(now time.Time, interval time.Duration) bool {
	if !st.Configured {
		return false
	}
	age := now.Sub(st.LastOK)
	return st.LastError != "" || st.LastOK.IsZero() || age < -10*time.Second || age > 2*interval+30*time.Second
}

// Syncer polls nx-baas and reconciles the PostgreSQL catalogue.
type Syncer struct {
	Store    Store
	Client   Source
	Interval time.Duration
	Log      *slog.Logger

	mu     sync.Mutex
	status Status
}

// Status returns the current sync snapshot.
func (s *Syncer) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Client == nil {
		return Status{Configured: false}
	}
	st := s.status
	st.Configured = true
	st.Stale = st.Delayed(time.Now(), s.Interval)
	return st
}

// Run polls on start and then every Interval until ctx is cancelled.
func (s *Syncer) Run(ctx context.Context) {
	if s.Client == nil {
		if s.Log != nil {
			s.Log.Info("no upstream configured; serving stored items only")
		}
		return
	}
	if s.Interval <= 0 {
		s.Interval = 60 * time.Second
	}
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		s.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once performs one full snapshot reconciliation.
func (s *Syncer) Once(ctx context.Context) {
	if s.Client == nil || s.Store == nil {
		return
	}
	items, err := s.Client.Catalog(ctx)
	var deleted int
	if err == nil {
		deleted, err = s.Store.ReplaceAll(ctx, items)
	}
	s.mu.Lock()
	s.status.Configured = true
	if err != nil {
		s.status.LastError = "sync failed"
		if s.Log != nil {
			s.Log.Warn("sync failed", "err", err)
		}
	} else {
		s.status.LastError = ""
		s.status.LastOK = time.Now()
		if s.Log != nil {
			s.Log.Debug("synced", "items", len(items), "deleted", deleted)
		}
	}
	s.mu.Unlock()
}
