package backups

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"garage/internal/records"
)

// WriteZIP makes a fresh safe copy and writes it and the parts receipts tree
// to dst.
func (b *Backups) WriteZIP(ctx context.Context, dst io.Writer, r *records.Records) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	snapshot, err := b.makeCopy(ctx, r, false)
	if err != nil {
		return err
	}
	z := zip.NewWriter(dst)
	if err := addFile(z, b.databaseName, snapshot); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(b.partsReceiptsPath))
	if err != nil {
		return err
	}
	defer root.Close()
	files := root.FS()
	if err := fs.WalkDir(files, filepath.Base(b.partsReceiptsPath), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			_, err := z.Create(name + "/")
			return err
		}
		if !entry.Type().IsRegular() {
			return &fs.PathError{Op: "archive regular file", Path: name, Err: fs.ErrInvalid}
		}
		f, err := files.Open(name)
		if err != nil {
			return err
		}
		return addOpenFile(z, name, f)
	}); err != nil {
		return err
	}
	return z.Close()
}

func addFile(z *zip.Writer, name, path string) error {
	f, err := os.Open(path)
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
