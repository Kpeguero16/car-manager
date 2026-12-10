// Package records is the only code that talks to SQLite. It opens the
// database in write-ahead log mode and upgrades it on start.
package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"garage/internal/partsreceipts"
)

// upgrades holds one step per database version. Step i takes the database
// from version i to version i+1. Never edit a step that has shipped; add a
// new one.
var upgrades = []string{
	`CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	) STRICT;
	CREATE TABLE sessions (
		token_hash BLOB PRIMARY KEY,
		ends_at_ms INTEGER NOT NULL -- Unix time in milliseconds
	) STRICT;`,
	`CREATE TABLE vehicles (
		id       INTEGER PRIMARY KEY,
		year     INTEGER, -- NULL when the mechanic left it blank
		make     TEXT NOT NULL,
		model    TEXT NOT NULL,
		customer TEXT NOT NULL,
		plate    TEXT NOT NULL,
		vin      TEXT NOT NULL
	) STRICT;`,
	// A job's id is its number. AUTOINCREMENT never hands out a number
	// twice, even after a delete, and the row put in sqlite_sequence makes
	// the first number 1001.
	`CREATE TABLE services (
		id            INTEGER PRIMARY KEY,
		name          TEXT NOT NULL,
		charges_cents INTEGER NOT NULL, -- what he charges for it
		parts_cents   INTEGER NOT NULL  -- what its parts usually cost
	) STRICT;
	CREATE UNIQUE INDEX services_name ON services (name COLLATE NOCASE);
	CREATE TABLE jobs (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		vehicle_id    INTEGER NOT NULL REFERENCES vehicles (id),
		date          TEXT NOT NULL,    -- YYYY-MM-DD
		odometer      INTEGER,          -- NULL when the mechanic left it blank
		spent_cents   INTEGER NOT NULL,
		charged_cents INTEGER NOT NULL,
		note          TEXT NOT NULL
	) STRICT;
	CREATE INDEX jobs_vehicle ON jobs (vehicle_id);
	INSERT INTO sqlite_sequence (name, seq) VALUES ('jobs', 1000);
	CREATE TABLE job_services (
		job_id     INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
		position   INTEGER NOT NULL, -- the order he added them in, from 0
		service_id INTEGER NOT NULL REFERENCES services (id),
		PRIMARY KEY (job_id, position)
	) STRICT;`,
	// A removed service that jobs use stays, hidden from the Prices tab and
	// the job form, so those jobs keep it.
	`ALTER TABLE services ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1));`,
	// An archived vehicle leaves the vehicle list and takes no new jobs.
	`ALTER TABLE vehicles ADD COLUMN archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1));`,
	// A service's reminder in months, or NULL for none. A vehicle that had
	// the service is due once that long has passed.
	`ALTER TABLE services ADD COLUMN reminder_months INTEGER CHECK (reminder_months > 0);`,
	// A parts receipt is a file in the parts receipts folder, under the name the
	// app gave it, attached to one job. name is the file's name as he
	// uploaded it.
	`CREATE TABLE parts_receipts (
		id     INTEGER PRIMARY KEY,
		job_id INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
		file   TEXT NOT NULL UNIQUE,
		name   TEXT NOT NULL
	) STRICT;
	CREATE INDEX parts_receipts_job ON parts_receipts (job_id);`,
	`ALTER TABLE parts_receipts ADD COLUMN pdf_pages INTEGER NOT NULL DEFAULT 0 CHECK (pdf_pages >= 0);`,
}

// Setting keys.
const (
	keyPasswordHash = "password_hash"
	keyPrintoutName = "printout_name"
)

// ErrAlreadySetUp is returned by SetUp when a password is already set.
var ErrAlreadySetUp = errors.New("records: a password is already set")

// Records is the open database, with the parts receipts folder that holds
// the files its parts receipts name.
type Records struct {
	db *sql.DB
	// files is the parts receipts folder. Only this package adds or removes
	// files in it, so a parts receipt's row and its files change together.
	files *partsreceipts.Folder
	// partsReceiptChanges is read-locked while a parts receipt's row and
	// files change, and write-locked by HoldPartsReceipts, so a backup never
	// sees one without the other.
	partsReceiptChanges sync.RWMutex
}

// Open opens the database file at path, creating it if needed, and upgrades
// it to the current version. Before upgrading an existing database it
// calls beforeUpgrade, which returns the path to the safe copy. files is the
// parts receipts folder.
func Open(path string, files *partsreceipts.Folder, beforeUpgrade func(*Records) (string, error)) (*Records, error) {
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("records: the database path %q must not contain ? or #", path)
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("records: check %s before opening: %w", path, err)
	}
	existing := info != nil && info.Size() > 0
	dsn := path + "?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL&_synchronous=NORMAL"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("records: open %s: %w", path, err)
	}
	r := &Records{db: db, files: files}
	if err := r.check(); err != nil {
		db.Close()
		return nil, err
	}
	if err := r.upgrade(existing, beforeUpgrade); err != nil {
		db.Close()
		return nil, err
	}
	return r, nil
}

// check makes sure the database is in write-ahead log mode.
func (r *Records) check() error {
	var mode string
	if err := r.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		return fmt.Errorf("records: read the journal mode: %w", err)
	}
	if !strings.EqualFold(mode, "wal") {
		return fmt.Errorf("records: the database is in %q journal mode, want WAL", mode)
	}
	return nil
}

// upgrade runs every upgrade step the database has not had yet, all in one
// transaction. A step that fails leaves the database as it was, so the safe
// copy named in the error matches it.
func (r *Records) upgrade(existing bool, beforeUpgrade func(*Records) (string, error)) error {
	var version int
	if err := r.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("records: read the database version: %w", err)
	}
	if version > len(upgrades) {
		return fmt.Errorf("records: the database is version %d, and this app knows versions up to %d; it was written by a newer app", version, len(upgrades))
	}
	var safeCopy string
	if existing && version < len(upgrades) {
		var err error
		safeCopy, err = beforeUpgrade(r)
		if err != nil {
			return err
		}
	}
	if version == len(upgrades) {
		return nil
	}
	failed := func(v int, err error) error {
		if safeCopy != "" {
			return fmt.Errorf("records: upgrade to version %d failed; pre-upgrade safe copy at %s: %w", v, safeCopy, err)
		}
		return fmt.Errorf("records: upgrade to version %d: %w", v, err)
	}
	tx, err := r.db.Begin()
	if err != nil {
		return failed(version+1, err)
	}
	defer tx.Rollback()
	for v := version + 1; v <= len(upgrades); v++ {
		if _, err := tx.Exec(upgrades[v-1]); err != nil {
			return failed(v, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(upgrades))); err != nil {
		return failed(len(upgrades), err)
	}
	if err := tx.Commit(); err != nil {
		return failed(len(upgrades), err)
	}
	return nil
}

// Close closes the database.
func (r *Records) Close() error { return r.db.Close() }

// PasswordHash returns the stored password hash, and false when no password
// is set.
func (r *Records) PasswordHash(ctx context.Context) (string, bool, error) {
	var hash string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", keyPasswordHash).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("records: read the password hash: %w", err)
	}
	return hash, true, nil
}

// SetUp stores the first password hash and the name on printouts. It returns
// ErrAlreadySetUp and changes nothing when a password is already set.
func (r *Records) SetUp(ctx context.Context, passwordHash, printoutName string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("records: set up: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING", keyPasswordHash, passwordHash)
	if err != nil {
		return fmt.Errorf("records: set up: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("records: set up: %w", err)
	} else if n == 0 {
		return ErrAlreadySetUp
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", keyPrintoutName, printoutName); err != nil {
		return fmt.Errorf("records: set up: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("records: set up: %w", err)
	}
	return nil
}

// AddSession stores a session that ends at ends.
func (r *Records) AddSession(ctx context.Context, tokenHash []byte, ends time.Time) error {
	if _, err := r.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, ends_at_ms) VALUES (?, ?)", tokenHash, ends.UnixMilli()); err != nil {
		return fmt.Errorf("records: add a session: %w", err)
	}
	return nil
}

// SessionEnd returns when the session ends, and false when there is no such
// session.
func (r *Records) SessionEnd(ctx context.Context, tokenHash []byte) (time.Time, bool, error) {
	var endsMS int64
	err := r.db.QueryRowContext(ctx, "SELECT ends_at_ms FROM sessions WHERE token_hash = ?", tokenHash).Scan(&endsMS)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("records: read a session: %w", err)
	}
	return time.UnixMilli(endsMS), true, nil
}

// RemoveSession removes one session. Removing a session that does not exist
// is not an error.
func (r *Records) RemoveSession(ctx context.Context, tokenHash []byte) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash); err != nil {
		return fmt.Errorf("records: remove a session: %w", err)
	}
	return nil
}

// RemoveSessionsEndedBy removes every session that ended at or before t.
func (r *Records) RemoveSessionsEndedBy(ctx context.Context, t time.Time) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE ends_at_ms <= ?", t.UnixMilli()); err != nil {
		return fmt.Errorf("records: remove ended sessions: %w", err)
	}
	return nil
}

// PrintoutName returns the name on printouts, or "" when none is set.
func (r *Records) PrintoutName(ctx context.Context) (string, error) {
	var name string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", keyPrintoutName).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("records: read the name on printouts: %w", err)
	}
	return name, nil
}

// SetPrintoutName stores the name on printouts.
func (r *Records) SetPrintoutName(ctx context.Context, name string) error {
	if err := setSetting(ctx, r.db, keyPrintoutName, name); err != nil {
		return fmt.Errorf("records: save the name on printouts: %w", err)
	}
	return nil
}

// ChangePassword stores a new password hash and removes every session except
// the one whose token hash is keep.
func (r *Records) ChangePassword(ctx context.Context, passwordHash string, keep []byte) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("records: change the password: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE settings SET value = ? WHERE key = ?", passwordHash, keyPasswordHash)
	if err != nil {
		return fmt.Errorf("records: change the password: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("records: change the password: %w", err)
	} else if n == 0 {
		// The reset command removed the password after it was checked.
		return errors.New("records: change the password: no password is set")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash != ?", keep); err != nil {
		return fmt.Errorf("records: change the password: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("records: change the password: %w", err)
	}
	return nil
}

// Setting keys for the slowdown of wrong guesses.
const (
	keyWrongGuesses   = "wrong_guesses"
	keyGuessesWaitEnd = "guesses_wait_ends_at_ms"
)

// WrongGuesses returns how many wrong passwords were typed in a row and when
// the current wait ends. Both are zero when nothing was guessed wrong.
func (r *Records) WrongGuesses(ctx context.Context) (int, time.Time, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT key, value FROM settings WHERE key IN (?, ?)", keyWrongGuesses, keyGuessesWaitEnd)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("records: read the wrong guesses: %w", err)
	}
	defer rows.Close()
	var count int
	var waitEnd time.Time
	for rows.Next() {
		var key string
		var value int64
		if err := rows.Scan(&key, &value); err != nil {
			return 0, time.Time{}, fmt.Errorf("records: read the wrong guesses: %w", err)
		}
		if key == keyWrongGuesses {
			count = int(value)
		} else {
			waitEnd = time.UnixMilli(value)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, time.Time{}, fmt.Errorf("records: read the wrong guesses: %w", err)
	}
	return count, waitEnd, nil
}

// SetWrongGuesses stores how many wrong passwords were typed in a row and
// when the current wait ends. A count of zero clears both.
func (r *Records) SetWrongGuesses(ctx context.Context, count int, waitEnd time.Time) error {
	if count == 0 {
		if _, err := r.db.ExecContext(ctx, "DELETE FROM settings WHERE key IN (?, ?)", keyWrongGuesses, keyGuessesWaitEnd); err != nil {
			return fmt.Errorf("records: clear the wrong guesses: %w", err)
		}
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("records: save the wrong guesses: %w", err)
	}
	defer tx.Rollback()
	for key, value := range map[string]int64{keyWrongGuesses: int64(count), keyGuessesWaitEnd: waitEnd.UnixMilli()} {
		if err := setSetting(ctx, tx, key, fmt.Sprint(value)); err != nil {
			return fmt.Errorf("records: save the wrong guesses: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("records: save the wrong guesses: %w", err)
	}
	return nil
}

// ResetPassword removes the password, every session and the count of wrong
// guesses. The name on printouts and the records stay.
func (r *Records) ResetPassword(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("records: reset the password: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN (?, ?, ?)", keyPasswordHash, keyWrongGuesses, keyGuessesWaitEnd); err != nil {
		return fmt.Errorf("records: reset the password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return fmt.Errorf("records: reset the password: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("records: reset the password: %w", err)
	}
	return nil
}

// setSetting stores one setting, replacing any earlier value.
func setSetting(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, key, value string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
