package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// PartsReceipt is a photo of what the mechanic paid for parts, attached to a
// job. The file is kept in the receipts folder under a name the app gave it.
type PartsReceipt struct {
	ID int64
	// Job is the number of the job it is attached to.
	Job int64
	// File is the name the app stored it under.
	File string
	// Name is the file's name as he uploaded it.
	Name string
}

// ErrNoPartsReceipt is returned for a parts receipt that does not exist.
var ErrNoPartsReceipt = errors.New("records: no such parts receipt")

// AddPartsReceipt attaches the stored file to the job with the given number.
// name is the file's name as uploaded. It returns ErrArchivedJob for a job on
// an archived vehicle and ErrNoJob when there is no such job.
func (r *Records) AddPartsReceipt(ctx context.Context, number int64, file, name string) error {
	err := r.addPartsReceipt(ctx, number, file, name)
	if err != nil && !errors.Is(err, ErrNoJob) && !errors.Is(err, ErrArchivedJob) {
		return fmt.Errorf("records: add a parts receipt to job %d: %w", number, err)
	}
	return err
}

func (r *Records) addPartsReceipt(ctx context.Context, number int64, file, name string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE id = ?", number).Scan(&found); err != nil {
		return err
	}
	if found == 0 {
		return ErrNoJob
	}
	if err := checkJobTakesChanges(ctx, tx, number); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO parts_receipts (job_id, file, name) VALUES (?, ?, ?)", number, file, name); err != nil {
		return err
	}
	return tx.Commit()
}

// PartsReceipts returns the job's parts receipts in the order they were
// attached.
func (r *Records) PartsReceipts(ctx context.Context, number int64) ([]PartsReceipt, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, job_id, file, name FROM parts_receipts WHERE job_id = ? ORDER BY id", number)
	if err != nil {
		return nil, fmt.Errorf("records: list the parts receipts of job %d: %w", number, err)
	}
	defer rows.Close()
	var list []PartsReceipt
	for rows.Next() {
		var p PartsReceipt
		if err := rows.Scan(&p.ID, &p.Job, &p.File, &p.Name); err != nil {
			return nil, fmt.Errorf("records: list the parts receipts of job %d: %w", number, err)
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records: list the parts receipts of job %d: %w", number, err)
	}
	return list, nil
}

// PartsReceipt returns the parts receipt with the given ID, or
// ErrNoPartsReceipt.
func (r *Records) PartsReceipt(ctx context.Context, id int64) (PartsReceipt, error) {
	p, err := readPartsReceipt(ctx, r.db, id)
	if err != nil && !errors.Is(err, ErrNoPartsReceipt) {
		return p, fmt.Errorf("records: read parts receipt %d: %w", id, err)
	}
	return p, err
}

func readPartsReceipt(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) (PartsReceipt, error) {
	var p PartsReceipt
	err := db.QueryRowContext(ctx, "SELECT id, job_id, file, name FROM parts_receipts WHERE id = ?", id).Scan(&p.ID, &p.Job, &p.File, &p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoPartsReceipt
	}
	return p, err
}

// RemovePartsReceipt takes the parts receipt with the given ID off its job
// and returns it, so the caller can delete its file. It returns
// ErrArchivedJob for a job on an archived vehicle and ErrNoPartsReceipt when
// there is no such parts receipt.
func (r *Records) RemovePartsReceipt(ctx context.Context, id int64) (PartsReceipt, error) {
	p, err := r.removePartsReceipt(ctx, id)
	if err != nil && !errors.Is(err, ErrNoPartsReceipt) && !errors.Is(err, ErrArchivedJob) {
		return p, fmt.Errorf("records: remove parts receipt %d: %w", id, err)
	}
	return p, err
}

func (r *Records) removePartsReceipt(ctx context.Context, id int64) (PartsReceipt, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return PartsReceipt{}, err
	}
	defer tx.Rollback()
	p, err := readPartsReceipt(ctx, tx, id)
	if err != nil {
		return p, err
	}
	if err := checkJobTakesChanges(ctx, tx, p.Job); err != nil {
		return p, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM parts_receipts WHERE id = ?", id); err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// partsReceiptFiles returns the names of the files of the job's parts
// receipts.
func partsReceiptFiles(ctx context.Context, tx *sql.Tx, number int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT file FROM parts_receipts WHERE job_id = ? ORDER BY id", number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}
