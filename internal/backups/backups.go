// Package backups makes safe copies and keeps the newest ones.
package backups

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	mu                sync.Mutex
	dir               string
	clock             clock.Clock
	databaseName      string
	partsReceiptsPath string
}

func New(dataDir, databaseName, partsReceiptsFolder string, c clock.Clock) *Backups {
	return &Backups{dir: filepath.Join(dataDir, Folder), clock: c, databaseName: databaseName, partsReceiptsPath: filepath.Join(dataDir, partsReceiptsFolder)}
}

// Last returns the time of the newest safe copy in the app's time zone.
func (b *Backups) Last() (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	copies, err := b.copies()
	if err != nil || len(copies) == 0 {
		return time.Time{}, err
	}
	return copies[len(copies)-1].at.In(b.clock.Now().Location()), nil
}

type safeCopy struct {
	name     string
	at       time.Time
	sequence uint64
}

func (b *Backups) copies() ([]safeCopy, error) {
	entries, err := os.ReadDir(b.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var copies []safeCopy
	for _, entry := range entries {
		if copy, ok := parseName(entry.Name()); ok && entry.Type().IsRegular() {
			copies = append(copies, copy)
		}
	}
	slices.SortFunc(copies, func(a, b safeCopy) int {
		return cmp.Compare(a.sequence, b.sequence)
	})
	return copies, nil
}

func parseName(name string) (safeCopy, bool) {
	at, suffix, ok := strings.Cut(name, "-")
	if !ok || len(at) != len(stamp) || !strings.HasSuffix(suffix, ".db") {
		return safeCopy{}, false
	}
	sequence, err := strconv.ParseUint(strings.TrimSuffix(suffix, ".db"), 10, 64)
	if err != nil || sequence == 0 {
		return safeCopy{}, false
	}
	t, err := time.Parse(stamp, at)
	return safeCopy{name: name, at: t, sequence: sequence}, err == nil
}

// Make publishes a complete SQLite safe copy before removing old copies.
func (b *Backups) Make(ctx context.Context, r *records.Records) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.makeCopy(ctx, r)
}

func (b *Backups) makeCopy(ctx context.Context, r *records.Records) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(b.dir, 0o750); err != nil {
		return "", err
	}
	copies, err := b.copies()
	if err != nil {
		return "", err
	}
	// Use creation order for retention even if the clock is set back.
	var sequence uint64 = 1
	if len(copies) > 0 {
		sequence = copies[len(copies)-1].sequence + 1
	}
	name := fmt.Sprintf("%s-%06d.db", b.clock.Now().UTC().Format(stamp), sequence)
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

	for len(copies) >= keep {
		if err := os.Remove(filepath.Join(b.dir, copies[0].name)); err != nil {
			return path, err
		}
		copies = copies[1:]
	}
	return path, nil
}
