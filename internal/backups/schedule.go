package backups

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"garage/internal/records"
)

func threeAM(on time.Time) time.Time {
	y, m, d := on.Date()
	return time.Date(y, m, d, 3, 0, 0, 0, on.Location())
}

// Start catches up if needed, then schedules one safe copy per night.
// The returned function stops the schedule and waits for a running copy.
func (b *Backups) Start(r *records.Records) func() {
	started := b.clock.Now()
	last, err := b.Last()
	dueNow := started.Equal(threeAM(started)) && last.Before(started)
	if err == nil && (last.IsZero() || started.Sub(last) > 24*time.Hour || dueNow) {
		_, err = b.Make(context.Background(), r)
	}
	if err != nil {
		slog.Error("startup backup failed", "err", err)
	}

	var mu sync.Mutex
	var cancel func()
	var stopped bool
	var schedule func(time.Time)
	schedule = func(after time.Time) {
		next := threeAM(after)
		if !next.After(after) {
			next = threeAM(after.AddDate(0, 0, 1))
		}
		cancel = b.clock.AfterFunc(next.Sub(b.clock.Now()), func() {
			mu.Lock()
			defer mu.Unlock()
			if stopped {
				return
			}
			if _, err := b.Make(context.Background(), r); err != nil {
				slog.Error("nightly backup failed", "err", err)
			}
			schedule(b.clock.Now())
		})
	}
	mu.Lock()
	schedule(started)
	mu.Unlock()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		cancel()
	}
}
