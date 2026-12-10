package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"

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

// Upload is a file he sent to attach to a job as a parts receipt.
type Upload struct {
	// Name is the file's name as he uploaded it.
	Name string
	// Open opens the file. AttachPartsReceipts closes what it returns.
	Open func() (io.ReadCloser, error)
}

// partsReceiptColumns are the columns a PartsReceipt is read from, in the
// order scanPartsReceipt reads them.
const partsReceiptColumns = "id, job_id, file, name, pdf_pages"

// scanPartsReceipt reads one row of partsReceiptColumns.
func scanPartsReceipt(row interface{ Scan(...any) error }) (PartsReceipt, error) {
	var p PartsReceipt
	err := row.Scan(&p.ID, &p.Job, &p.StoredName, &p.UploadedName, &p.PDFPages)
	return p, err
}

// rowQuerier is the database or a transaction, for a read that runs in
// either.
type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// AttachPartsReceipts checks, converts and stores each upload in turn, and
// attaches it to the job with the given number. A parts receipt's files are
// stored before its row is saved, so no row names a missing file. A file the
// app refuses, can't read or can't store is skipped, and each message it
// returns names one such file and says why. It returns ErrArchivedJob for a
// job on an archived vehicle and ErrNoJob when there is no such job, and then
// attaches nothing more.
func (r *Records) AttachPartsReceipts(ctx context.Context, number int64, uploads []Upload) ([]string, error) {
	if len(uploads) == 0 {
		return nil, nil
	}
	// Check the job first, so a job that takes no parts receipts converts
	// nothing.
	if err := checkJobTakesPartsReceipts(ctx, r.db, number); err != nil {
		if !errors.Is(err, ErrNoJob) && !errors.Is(err, ErrArchivedJob) {
			err = fmt.Errorf("records: attach parts receipts to job %d: %w", number, err)
		}
		return nil, err
	}
	var skipped []string
	for _, u := range uploads {
		name := uploadName(u.Name)
		err := r.attachPartsReceipt(ctx, number, name, u)
		var problem *partsreceipts.Problem
		switch {
		case err == nil:
		case errors.Is(err, ErrNoJob), errors.Is(err, ErrArchivedJob):
			return skipped, err
		case errors.As(err, &problem):
			skipped = append(skipped, problem.Message)
		default:
			// The other files still go on the job, so the page says which
			// one is missing.
			slog.Error("a parts receipt could not be stored", "job", number, "err", err)
			skipped = append(skipped, partsreceipts.NotStored(name).Message)
		}
	}
	return skipped, nil
}

// attachPartsReceipt stores one upload under name and saves its row. It holds
// the read lock from storing the file to saving the row, so a backup gets
// both or neither.
func (r *Records) attachPartsReceipt(ctx context.Context, number int64, name string, u Upload) error {
	upload, err := u.Open()
	if err != nil {
		return err
	}
	defer upload.Close()
	r.partsReceiptChanges.RLock()
	defer r.partsReceiptChanges.RUnlock()
	stored, err := r.files.Add(ctx, name, upload)
	if err != nil {
		return err
	}
	if err := r.addPartsReceipt(ctx, PartsReceipt{Job: number, StoredFile: stored, UploadedName: name}); err != nil {
		r.removeFiles(stored.Names()...)
		return err
	}
	return nil
}

func (r *Records) addPartsReceipt(ctx context.Context, p PartsReceipt) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The job may have been deleted, or its vehicle archived, while the
	// file was converted.
	if err := checkJobTakesPartsReceipts(ctx, tx, p.Job); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO parts_receipts (job_id, file, name, pdf_pages) VALUES (?, ?, ?, ?)", p.Job, p.StoredName, p.UploadedName, p.PDFPages); err != nil {
		return err
	}
	return tx.Commit()
}

// checkJobTakesPartsReceipts returns ErrNoJob unless there is a job with the
// given number, and ErrArchivedJob when it is on an archived vehicle.
func checkJobTakesPartsReceipts(ctx context.Context, q rowQuerier, number int64) error {
	var found int
	var archived bool
	if err := q.QueryRowContext(ctx,
		"SELECT COUNT(*), COALESCE(MAX(v.archived), 0) FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id WHERE j.id = ?", number).Scan(&found, &archived); err != nil {
		return err
	}
	if found == 0 {
		return ErrNoJob
	}
	if archived {
		return ErrArchivedJob
	}
	return nil
}

// uploadName is a file's name as he uploaded it, as the app keeps and shows
// it: spaces run together, a long name cut short, and a phrase for a file
// with no name.
func uploadName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120]) + "…"
	}
	if name == "" {
		return "a file with no name"
	}
	return name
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

func readPartsReceipt(ctx context.Context, q rowQuerier, id int64) (PartsReceipt, error) {
	p, err := scanPartsReceipt(q.QueryRowContext(ctx, "SELECT "+partsReceiptColumns+" FROM parts_receipts WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoPartsReceipt
	}
	return p, err
}

// OpenPartsReceipt opens a file of the parts receipt with the given ID: the
// photo, or the PDF as uploaded, when page is 0, and otherwise the picture of
// that page of a PDF. The caller closes the file. It returns
// ErrNoPartsReceipt when there is no such parts receipt or page, including
// one removed while it was being opened. A file missing while its row is
// still there is an error, as no row should name a missing file.
func (r *Records) OpenPartsReceipt(ctx context.Context, id int64, page int) (PartsReceipt, *os.File, error) {
	p, err := r.PartsReceipt(ctx, id)
	if err != nil {
		return p, nil, err
	}
	name := p.StoredName
	if page != 0 {
		if page < 1 || page > p.PictureCount() {
			return p, nil, ErrNoPartsReceipt
		}
		name = p.PictureName(page)
	}
	f, err := r.files.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		// Removed since its row was read, unless the row is still there.
		if _, again := readPartsReceipt(ctx, r.db, id); errors.Is(again, ErrNoPartsReceipt) {
			return p, nil, ErrNoPartsReceipt
		}
	}
	return p, f, err
}

// RemovePartsReceipt takes the parts receipt with the given ID off its job,
// then deletes its files. It returns ErrArchivedJob for a job on an archived
// vehicle and ErrNoPartsReceipt when there is no such parts receipt.
func (r *Records) RemovePartsReceipt(ctx context.Context, id int64) error {
	r.partsReceiptChanges.RLock()
	defer r.partsReceiptChanges.RUnlock()
	p, err := r.removePartsReceipt(ctx, id)
	if err != nil {
		if !errors.Is(err, ErrNoPartsReceipt) && !errors.Is(err, ErrArchivedJob) {
			err = fmt.Errorf("records: remove parts receipt %d: %w", id, err)
		}
		return err
	}
	r.removeFiles(p.Names()...)
	return nil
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

// removeFiles deletes stored files whose rows are gone. A file it can't
// delete only takes up space, so it is logged and nothing else changes.
func (r *Records) removeFiles(names ...string) {
	if err := r.files.Remove(names...); err != nil {
		slog.Error("a parts receipt file was left in the parts receipts folder", "err", err)
	}
}

// HoldPartsReceipts runs fn while no parts receipt is attached or removed and
// no job is deleted, and gives it the parts receipts folder to read. A safe
// copy made inside fn names only files that fn can read. fn must not attach
// or remove a parts receipt or delete a job, since those wait for it.
func (r *Records) HoldPartsReceipts(fn func(folder fs.FS) error) error {
	r.partsReceiptChanges.Lock()
	defer r.partsReceiptChanges.Unlock()
	root, err := r.files.OpenRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	return fn(root.FS())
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
