// Package backups makes safe copies and keeps the newest ones.
package backups

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"garage/internal/clock"
	"garage/internal/records"
)

const (
	Folder = "backups"
	stamp  = "20060102T150405.000000000Z"
	keep   = 30
)

type Backups struct {
	mu           sync.Mutex
	dir          string
	clock        clock.Clock
	databaseName string
	receiptsPath string
}

func New(dataDir, databaseName, receiptsFolder string, c clock.Clock) *Backups {
	return &Backups{dir: filepath.Join(dataDir, Folder), clock: c, databaseName: databaseName, receiptsPath: filepath.Join(dataDir, receiptsFolder)}
}

// Last returns the time of the newest safe copy in the app's time zone.
func (b *Backups) Last() (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	copies, err := b.copies()
	if err != nil || len(copies) == 0 {
		return time.Time{}, err
	}
	t, _ := copyTime(copies[len(copies)-1])
	return t.In(b.clock.Now().Location()), nil
}

func (b *Backups) copies() ([]string, error) {
	entries, err := os.ReadDir(b.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if _, ok := copyTime(entry.Name()); ok && entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func copyTime(name string) (time.Time, bool) {
	at, suffix, ok := strings.Cut(name, "-")
	if !ok || !strings.HasSuffix(suffix, ".db") {
		return time.Time{}, false
	}
	t, err := time.Parse(stamp, at)
	return t, err == nil
}

// Make publishes a complete SQLite safe copy before removing old copies.
func (b *Backups) Make(ctx context.Context, r *records.Records) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.makeCopy(ctx, r)
}

func (b *Backups) makeCopy(ctx context.Context, r *records.Records) (string, error) {
	if err := os.MkdirAll(b.dir, 0o750); err != nil {
		return "", err
	}
	copies, err := b.copies()
	if err != nil {
		return "", err
	}
	now := b.clock.Now().UTC().Format(stamp)
	// The suffix orders copies made at the same clock time.
	var sequence int
	for _, name := range copies {
		if strings.HasPrefix(name, now+"-") {
			fmt.Sscanf(name[len(now)+1:], "%d.db", &sequence)
		}
	}
	name := fmt.Sprintf("%s-%06d.db", now, sequence+1)
	path := filepath.Join(b.dir, name)

	f, err := os.CreateTemp(b.dir, ".copy-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := r.SafeCopy(ctx, f.Name()); err != nil {
		return "", err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return "", err
	}

	copies = append(copies, name)
	slices.Sort(copies)
	for len(copies) > keep {
		if err := os.Remove(filepath.Join(b.dir, copies[0])); err != nil {
			return path, err
		}
		copies = copies[1:]
	}
	return path, nil
}
