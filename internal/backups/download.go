package backups

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"os"
	"path"

	"garage/internal/records"
)

// WriteZIP makes a fresh safe copy and writes it and the parts receipts tree
// to dst. No parts receipt is attached or removed while it does, so the zip
// holds every file the copy's parts receipts name.
func (b *Backups) WriteZIP(ctx context.Context, dst io.Writer, r *records.Records) error {
	return r.HoldPartsReceipts(func(folder fs.FS) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		snapshot, err := b.makeCopy(ctx, r)
		if err != nil {
			return err
		}
		z := zip.NewWriter(dst)
		if err := addFile(z, b.databaseName, snapshot); err != nil {
			return err
		}
		if err := fs.WalkDir(folder, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			// The zip keeps the folder's own name, as in the data folder.
			inZIP := path.Join(b.partsReceiptsFolder, name)
			if entry.IsDir() {
				_, err := z.Create(inZIP + "/")
				return err
			}
			if !entry.Type().IsRegular() {
				return &fs.PathError{Op: "archive regular file", Path: inZIP, Err: fs.ErrInvalid}
			}
			f, err := folder.Open(name)
			if err != nil {
				return err
			}
			return addOpenFile(z, inZIP, f)
		}); err != nil {
			return err
		}
		return z.Close()
	})
}

func addFile(z *zip.Writer, name, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	return addOpenFile(z, name, f)
}

func addOpenFile(z *zip.Writer, name string, f fs.File) error {
	defer f.Close()
	dst, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, f)
	return err
}
