// Package app puts the modules together into one HTTP handler.
package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"garage/internal/backups"
	"garage/internal/clock"
	"garage/internal/partsreceipts"
	"garage/internal/records"
	"garage/internal/signin"
	"garage/internal/web"
)

// DatabaseFile is the name of the database file in the data folder.
const DatabaseFile = "garage.db"

// PartsReceiptsFolder is the name of the folder beside the database that
// holds the parts receipt files.
const PartsReceiptsFolder = "parts-receipts"

// Config says where the app keeps its data and which clock it reads. DataDir
// and Clock are required.
type Config struct {
	DataDir string
	Clock   clock.Clock
	// Version is the app's version, shown on the Settings tab.
	Version string
}

// App is the whole garage manager, ready to serve.
type App struct {
	records     *records.Records
	web         *web.Server
	stopBackups func()
}

// New opens the database in cfg.DataDir, creating the folder, the file and
// the parts receipts folder if they are missing, and upgrades the database.
func New(cfg Config) (*App, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("make the data folder: %w", err)
	}
	copies := backups.New(cfg.DataDir, DatabaseFile, PartsReceiptsFolder, cfg.Clock)
	r, err := openRecords(context.Background(), cfg.DataDir, copies)
	if err != nil {
		return nil, err
	}
	w, err := web.New(signin.New(r, cfg.Clock), r, cfg.Clock, copies)
	if err != nil {
		r.Close()
		return nil, err
	}
	w.Version = cfg.Version
	return &App{records: r, web: w, stopBackups: copies.Start(r)}, nil
}

// openRecords opens the parts receipts folder, creating it if it is missing,
// and the database that keeps its records.
func openRecords(ctx context.Context, dataDir string, copies *backups.Backups) (*records.Records, error) {
	files, err := partsreceipts.Open(filepath.Join(dataDir, PartsReceiptsFolder))
	if err != nil {
		return nil, err
	}
	return records.Open(filepath.Join(dataDir, DatabaseFile), files, func(r *records.Records) (string, error) {
		path, err := copies.MakeBeforeUpgrade(ctx, r)
		if err != nil {
			return "", fmt.Errorf("make a safe copy before upgrading: %w", err)
		}
		return path, nil
	})
}

// Handler serves every page of the app.
func (a *App) Handler() http.Handler { return a.web }

// Close closes the database.
func (a *App) Close() error {
	a.stopBackups()
	return a.records.Close()
}

// ResetPassword removes the password and every session from the database in
// dataDir, for a mechanic who forgot the password. It does not create a
// database, and the app may be running while it does this.
func ResetPassword(ctx context.Context, dataDir string) error {
	path := filepath.Join(dataDir, DatabaseFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("there is no database at %s; check the data folder", path)
	} else if err != nil {
		return err
	}
	copies := backups.New(dataDir, DatabaseFile, PartsReceiptsFolder, clock.System{})
	r, err := openRecords(ctx, dataDir, copies)
	if err != nil {
		return err
	}
	defer r.Close()
	return signin.New(r, clock.System{}).Reset(ctx)
}
