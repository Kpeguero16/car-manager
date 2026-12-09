package records

import (
	"context"
	"fmt"
	"os"
)

// SafeCopy asks SQLite to write a consistent snapshot to an empty file.
func (r *Records) SafeCopy(ctx context.Context, path string) error {
	if err := r.safeCopy(ctx, path); err != nil {
		return fmt.Errorf("records: make a safe copy at %s: %w", path, err)
	}
	return nil
}

func (r *Records) safeCopy(ctx context.Context, path string) error {
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return err
	}
	// VACUUM INTO does not always sync the destination before returning.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
