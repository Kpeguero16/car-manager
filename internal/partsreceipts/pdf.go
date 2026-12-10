package partsreceipts

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// maxPDFPictures is the most pages of a PDF that get a picture. The database
// keeps only each PDF parts receipt's page count, and PictureCount works out
// its pictures from this number. Raising it would make stored PDFs of more
// than 20 pages link to pictures that don't exist. Lowering it would hide
// pictures that do exist and leave them in the folder when the parts receipt
// is removed or its job deleted. To change it, first add a database upgrade
// step that stores each PDF's picture count, filled in as min(pdf_pages, 20).
// Then have records save that count in each new PDF's row, and read it
// instead of this number.
const maxPDFPictures = 20
const pdfDPI = 150

// StoredFile names a parts receipt in the folder. PDFPages is the total
// number of pages in a PDF, or zero for a photo.
type StoredFile struct {
	StoredName string
	PDFPages   int
}

func (f StoredFile) PictureCount() int { return min(f.PDFPages, maxPDFPictures) }

func (f StoredFile) PictureName(page int) string {
	return fmt.Sprintf("%s-%d.jpg", strings.TrimSuffix(f.StoredName, ".pdf"), page)
}

// Names lists the original stored file and all its PDF page pictures.
func (f StoredFile) Names() []string {
	names := []string{f.StoredName}
	for page := 1; page <= f.PictureCount(); page++ {
		names = append(names, f.PictureName(page))
	}
	return names
}

func (f *Folder) addPDF(ctx context.Context, name, in string) (StoredFile, error) {
	// Keep conversion scratch files beside the receipts folder, so copying
	// the folder only picks up completed files.
	staging, err := os.MkdirTemp(filepath.Dir(f.dir), ".parts-receipt-pdf-*")
	if err != nil {
		return StoredFile{}, fmt.Errorf("partsreceipts: stage PDF conversion: %w", err)
	}
	defer os.RemoveAll(staging)

	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	pages, err := pdfPageCount(ctx, in)
	if err != nil {
		return StoredFile{}, unreadablePDF(name, err)
	}
	stored, err := newName(".pdf")
	if err != nil {
		return StoredFile{}, err
	}
	result := StoredFile{StoredName: stored, PDFPages: pages}
	prefix := filepath.Join(staging, "page")
	if _, err := pdfTool(ctx, "pdftoppm", "-f", "1", "-l", strconv.Itoa(result.PictureCount()),
		"-r", strconv.Itoa(pdfDPI), "-jpeg", in, prefix); err != nil {
		return StoredFile{}, unreadablePDF(name, err)
	}
	// Poppler zero-pads the page numbers to the width of the page count.
	// Sorting the generated names therefore puts the pictures in page order.
	entries, err := os.ReadDir(staging)
	if err != nil {
		return StoredFile{}, fmt.Errorf("partsreceipts: list PDF page pictures: %w", err)
	}
	if len(entries) != result.PictureCount() {
		return StoredFile{}, unreadablePDF(name, fmt.Errorf("expected %d page pictures, got %d", result.PictureCount(), len(entries)))
	}
	pictures := make([]string, 0, len(entries))
	for _, entry := range entries {
		path := filepath.Join(staging, entry.Name())
		head, err := readHead(path)
		if err != nil || !bytes.HasPrefix(head, jpegMagic) {
			return StoredFile{}, unreadablePDF(name, fmt.Errorf("conversion did not produce a JPEG"))
		}
		pictures = append(pictures, path)
	}
	original := filepath.Join(staging, stored)
	if err := copyPDF(in, original); err != nil {
		return StoredFile{}, fmt.Errorf("partsreceipts: keep the PDF: %w", err)
	}
	names := result.Names()
	for i, from := range append([]string{original}, pictures...) {
		if err := os.Rename(from, filepath.Join(f.dir, names[i])); err != nil {
			if removeErr := f.Remove(names[:i]...); removeErr != nil {
				slog.Error("could not clean up a parts receipt", "err", removeErr)
			}
			return StoredFile{}, fmt.Errorf("partsreceipts: store the PDF: %w", err)
		}
	}
	return result, nil
}

func copyPDF(in, out string) error {
	input, err := os.Open(in)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	if closeErr := output.Close(); err == nil {
		err = closeErr
	}
	return err
}

func pdfPageCount(ctx context.Context, in string) (int, error) {
	info, err := pdfTool(ctx, "pdfinfo", in)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(string(info), "\n")
	// pdfinfo prints metadata before its document properties. Read from the
	// end so a line embedded in an uploaded title cannot supply the count.
	for i := len(lines) - 1; i >= 0; i-- {
		if value, ok := strings.CutPrefix(lines[i], "Pages:"); ok {
			if count, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && count > 0 {
				return count, nil
			}
			break
		}
	}
	return 0, fmt.Errorf("pdfinfo did not give a page count")
}

func pdfTool(ctx context.Context, tool string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	return out, nil
}

func unreadablePDF(name string, err error) *Problem {
	slog.Warn("could not convert a PDF parts receipt", "err", err)
	return skipped(name, "the app couldn't read it as a PDF")
}
