// Package backups makes safe copies and keeps the newest ones.
package backups

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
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
	mu           sync.Mutex
	dir          string
	clock        clock.Clock
	databaseName string
	// partsReceiptsFolder is the parts receipts folder's name, which the
	// download zip keeps.
	partsReceiptsFolder string
}

func New(dataDir, databaseName, partsReceiptsFolder string, c clock.Clock) *Backups {
	return &Backups{dir: filepath.Join(dataDir, Folder), clock: c, databaseName: databaseName, partsReceiptsFolder: partsReceiptsFolder}
}

// Last returns the time of the newest safe copy in the app's time zone.
func (b *Backups) Last() (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	copies, err := b.copies()
	if err != nil {
		return time.Time{}, err
	}
	newest, ok := newestOf(copies)
	if !ok {
		return time.Time{}, nil
	}
	return newest.at.In(b.clock.Now().Location()), nil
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

// MakeBeforeUpgrade makes the safe copy taken before the database is
// upgraded. When the newest copy already holds the same bytes, it returns
// that copy instead. After a failed upgrade, Docker restarts the app and each
// start tries again, so a new copy on each try would delete the older ones.
func (b *Backups) MakeBeforeUpgrade(ctx context.Context, r *records.Records) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	tmp, copies, err := b.snapshot(ctx, r)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if newest, ok := newestOf(copies); ok {
		path := filepath.Join(b.dir, newest.name)
		same, err := sameBytes(tmp, path)
		if err != nil {
			// A copy the app cannot read, such as one restored by root,
			// must not stop the upgrade. Make a new copy instead.
			slog.Warn("compare with the newest safe copy", "err", err)
		} else if same {
			return path, nil
		}
	}
	return b.publish(tmp, copies)
}

func (b *Backups) makeCopy(ctx context.Context, r *records.Records) (string, error) {
	tmp, copies, err := b.snapshot(ctx, r)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	return b.publish(tmp, copies)
}

// snapshot has SQLite write a safe copy to a temporary file in the backups
// folder. It returns that file and the existing copies, oldest first.
func (b *Backups) snapshot(ctx context.Context, r *records.Records) (string, []safeCopy, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(b.dir, 0o750); err != nil {
		return "", nil, err
	}
	copies, err := b.copies()
	if err != nil {
		return "", nil, err
	}
	f, err := os.CreateTemp(b.dir, ".copy-*")
	if err != nil {
		return "", nil, err
	}
	tmp := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", nil, err
	}
	if err := r.SafeCopy(ctx, tmp); err != nil {
		os.Remove(tmp)
		return "", nil, err
	}
	return tmp, copies, nil
}

// publish gives the safe copy in tmp its dated name, then removes the
// oldest copies beyond keep.
func (b *Backups) publish(tmp string, copies []safeCopy) (string, error) {
	// Use creation order for retention even if the clock is set back.
	var sequence uint64 = 1
	if newest, ok := newestOf(copies); ok {
		sequence = newest.sequence + 1
	}
	name := fmt.Sprintf("%s-%06d.db", b.clock.Now().UTC().Format(stamp), sequence)
	path := filepath.Join(b.dir, name)
	if err := os.Rename(tmp, path); err != nil {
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

// newestOf returns the last of copies, which are oldest first.
func newestOf(copies []safeCopy) (safeCopy, bool) {
	if len(copies) == 0 {
		return safeCopy{}, false
	}
	return copies[len(copies)-1], true
}

// sameBytes reports whether the files at a and b hold the same bytes.
func sameBytes(a, b string) (bool, error) {
	x, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}
