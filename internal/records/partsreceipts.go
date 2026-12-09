package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"garage/internal/partsreceipts"
)

// PartsReceipt is a photo or PDF of what the mechanic paid for parts, attached to a
// job. The file is kept in the parts receipts folder under a name the app
// gave it.
type PartsReceipt struct {
	ID int64
	// Job is the number of the job it is attached to.
	Job int64
	partsreceipts.StoredFile
	// UploadedName is the file's name as he uploaded it.
	UploadedName string
}

// ErrNoPartsReceipt is returned for a parts receipt that does not exist.
var ErrNoPartsReceipt = errors.New("records: no such parts receipt")

// partsReceiptColumns are the columns a PartsReceipt is read from, in the
// order scanPartsReceipt reads them.
const partsReceiptColumns = "id, job_id, file, name, pdf_pages"

// scanPartsReceipt reads one row of partsReceiptColumns.
func scanPartsReceipt(row interface{ Scan(...any) error }) (PartsReceipt, error) {
	var p PartsReceipt
	err := row.Scan(&p.ID, &p.Job, &p.StoredName, &p.UploadedName, &p.PDFPages)
	return p, err
}

// AddPartsReceipt attaches the stored file p names to job p.Job. Its ID is
// ignored. It returns ErrArchivedJob for a job on an archived vehicle and
// ErrNoJob when there is no such job.
func (r *Records) AddPartsReceipt(ctx context.Context, p PartsReceipt) error {
	err := r.addPartsReceipt(ctx, p)
	if err != nil && !errors.Is(err, ErrNoJob) && !errors.Is(err, ErrArchivedJob) {
		return fmt.Errorf("records: add a parts receipt to job %d: %w", p.Job, err)
	}
	return err
}

func (r *Records) addPartsReceipt(ctx context.Context, p PartsReceipt) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found int
	var archived bool
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*), COALESCE(MAX(v.archived), 0) FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id WHERE j.id = ?", p.Job).Scan(&found, &archived); err != nil {
		return err
	}
	if found == 0 {
		return ErrNoJob
	}
	if archived {
		return ErrArchivedJob
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO parts_receipts (job_id, file, name, pdf_pages) VALUES (?, ?, ?, ?)", p.Job, p.StoredName, p.UploadedName, p.PDFPages); err != nil {
		return err
	}
	return tx.Commit()
}

// PartsReceipts returns the job's parts receipts in the order they were
// attached.
func (r *Records) PartsReceipts(ctx context.Context, number int64) ([]PartsReceipt, error) {
	list, err := r.partsReceipts(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("records: list the parts receipts of job %d: %w", number, err)
	}
	return list, nil
}

func (r *Records) partsReceipts(ctx context.Context, number int64) ([]PartsReceipt, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+partsReceiptColumns+" FROM parts_receipts WHERE job_id = ? ORDER BY id", number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []PartsReceipt
	for rows.Next() {
		p, err := scanPartsReceipt(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// VehiclePartsReceipts returns the vehicle's parts receipts by job number,
// with each job's receipts in the order they were attached.
func (r *Records) VehiclePartsReceipts(ctx context.Context, vehicle int64) (map[int64][]PartsReceipt, error) {
	list, err := r.vehiclePartsReceipts(ctx, vehicle)
	if err != nil {
		return nil, fmt.Errorf("records: list the parts receipts of vehicle %d: %w", vehicle, err)
	}
	return list, nil
}

func (r *Records) vehiclePartsReceipts(ctx context.Context, vehicle int64) (map[int64][]PartsReceipt, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+partsReceiptColumns+" FROM parts_receipts WHERE job_id IN (SELECT id FROM jobs WHERE vehicle_id = ?) ORDER BY id", vehicle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make(map[int64][]PartsReceipt)
	for rows.Next() {
		p, err := scanPartsReceipt(rows)
		if err != nil {
			return nil, err
		}
		list[p.Job] = append(list[p.Job], p)
	}
	return list, rows.Err()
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
	p, err := scanPartsReceipt(db.QueryRowContext(ctx, "SELECT "+partsReceiptColumns+" FROM parts_receipts WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoPartsReceipt
	}
	return p, err
}

// RemovePartsReceipt takes the parts receipt with the given ID off its job.
// The caller deletes its files. It returns ErrArchivedJob for a job on an
// archived vehicle and ErrNoPartsReceipt when there is no such parts
// receipt.
func (r *Records) RemovePartsReceipt(ctx context.Context, id int64) error {
	err := r.removePartsReceipt(ctx, id)
	if err != nil && !errors.Is(err, ErrNoPartsReceipt) && !errors.Is(err, ErrArchivedJob) {
		return fmt.Errorf("records: remove parts receipt %d: %w", id, err)
	}
	return err
}

func (r *Records) removePartsReceipt(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := readPartsReceipt(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := checkJobTakesChanges(ctx, tx, p.Job); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM parts_receipts WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// partsReceiptFiles returns the stored names of the job's parts receipts.
func partsReceiptFiles(ctx context.Context, tx *sql.Tx, number int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT file, pdf_pages FROM parts_receipts WHERE job_id = ? ORDER BY id", number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []string
	for rows.Next() {
		var f partsreceipts.StoredFile
		if err := rows.Scan(&f.StoredName, &f.PDFPages); err != nil {
			return nil, err
		}
		files = append(files, f.Names()...)
	}
	return files, rows.Err()
}
