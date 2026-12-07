// Package partsreceipts keeps the parts receipt files. It checks an uploaded
// file, converts it and stores it in the receipts folder, and it opens and
// removes the stored files. The records of which job has which file are in
// the records package.
//
// Photos are converted by vipsthumbnail, from Debian's libvips-tools, which
// the app runs as a separate program, as docs/adr/0001 records.
package partsreceipts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

// MaxSize is the largest file the app accepts, in bytes.
const MaxSize = 25 << 20

// LongSide is the most pixels a stored photo has on its long side.
const LongSide = 2000

// timeLimit is how long one conversion may run before the app gives up on
// the file.
const timeLimit = 2 * time.Minute

// Problem says why the app refused a file or could not read it, in words for
// the mechanic, such as "it is over 25 MB".
type Problem struct{ Reason string }

func (p *Problem) Error() string { return p.Reason }

var (
	errNotAPhoto  = &Problem{"it isn't a JPEG, PNG or HEIC photo"}
	errTooBig     = &Problem{"it is over 25 MB"}
	errUnreadable = &Problem{"the app couldn't read it as a photo"}
)

// TooBig is the *Problem for a file over MaxSize, for a caller that knows the
// size before reading the file.
var TooBig error = errTooBig

// Folder is the receipts folder.
type Folder struct {
	dir string
}

// Open returns the receipts folder at dir, and creates it if it is missing.
func Open(dir string) (*Folder, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("partsreceipts: make the receipts folder: %w", err)
	}
	return &Folder{dir: dir}, nil
}

// Add checks the uploaded file, converts it and stores it, and returns the
// name it is stored under. A photo is stored as a JPEG of at most LongSide
// pixels on its long side, turned upright by its orientation tag. Add
// returns a *Problem when it refuses the file or cannot read it.
func (f *Folder) Add(ctx context.Context, upload io.Reader) (string, error) {
	// The tool reads the upload from a file whose name the app made, so no
	// name he chose reaches its command line.
	in, err := os.CreateTemp("", "parts-receipt-*")
	if err != nil {
		return "", fmt.Errorf("partsreceipts: keep the upload: %w", err)
	}
	defer os.Remove(in.Name())
	n, err := io.Copy(in, io.LimitReader(upload, MaxSize+1))
	if closeErr := in.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("partsreceipts: keep the upload: %w", err)
	}
	if n > MaxSize {
		return "", errTooBig
	}
	head, err := readHead(in.Name())
	if err != nil {
		return "", fmt.Errorf("partsreceipts: read the upload: %w", err)
	}
	if !isPhoto(head) {
		return "", errNotAPhoto
	}

	name, err := newName()
	if err != nil {
		return "", err
	}
	out := filepath.Join(f.dir, name)
	if err := convertPhoto(ctx, in.Name(), out); err != nil {
		os.Remove(out)
		return "", err
	}
	return name, nil
}

// convertPhoto runs vipsthumbnail on the photo in, and writes the JPEG to
// out. Any failure means the photo could not be read.
func convertPhoto(ctx context.Context, in, out string) error {
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	// "2000x2000>" fits the photo in that square and never makes it bigger.
	// vipsthumbnail turns the photo upright by its orientation tag. keep=icc
	// drops every other piece of metadata, such as where it was taken, and
	// keeps the color profile.
	cmd := exec.CommandContext(ctx, "vipsthumbnail",
		"--size", fmt.Sprintf("%dx%d>", LongSide, LongSide),
		"-o", out+"[Q=85,keep=icc]",
		in)
	cmd.WaitDelay = 5 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		slog.Warn("vipsthumbnail could not convert a parts receipt", "err", err, "stderr", stderr.String())
		return errUnreadable
	}
	head, err := readHead(out)
	if err != nil || !bytes.HasPrefix(head, jpegMagic) {
		slog.Warn("vipsthumbnail wrote no JPEG for a parts receipt", "err", err)
		return errUnreadable
	}
	return nil
}

// readHead returns the first bytes of the file at path, enough to tell its
// type.
func readHead(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	head := make([]byte, 64)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return head[:n], nil
}

var (
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	// The brands of an HEIC file's ftyp box: an iPhone writes "heic".
	heicBrands = map[string]bool{"heic": true, "heix": true, "heim": true, "heis": true, "hevc": true, "hevx": true}
)

// isPhoto reports whether the file that starts with head is a JPEG, a PNG or
// an HEIC photo, by its content rather than its name.
func isPhoto(head []byte) bool {
	if bytes.HasPrefix(head, jpegMagic) || bytes.HasPrefix(head, pngMagic) {
		return true
	}
	// An HEIC file starts with an ftyp box: its size, "ftyp", the major
	// brand, a version, then the compatible brands, four bytes each.
	if len(head) < 16 || string(head[4:8]) != "ftyp" {
		return false
	}
	size := int(head[0])<<24 | int(head[1])<<16 | int(head[2])<<8 | int(head[3])
	if size < 16 || size > len(head) {
		size = len(head)
	}
	if heicBrands[string(head[8:12])] {
		return true
	}
	for i := 16; i+4 <= size; i += 4 {
		if heicBrands[string(head[i:i+4])] {
			return true
		}
	}
	return false
}

// A stored file's name: 32 hexadecimal digits and its extension. Only names
// the app made pass.
var storedName = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)

// newName makes a name for a stored photo that no other file has.
func newName() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("partsreceipts: make a file name: %w", err)
	}
	return hex.EncodeToString(b) + ".jpg", nil
}

// path is where the stored file with the given name is. It refuses a name
// the app did not make.
func (f *Folder) path(name string) (string, error) {
	if !storedName.MatchString(name) {
		return "", fmt.Errorf("partsreceipts: %q is not the name of a stored file", name)
	}
	return filepath.Join(f.dir, name), nil
}

// Open opens the stored file with the given name.
func (f *Folder) Open(name string) (*os.File, error) {
	path, err := f.path(name)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("partsreceipts: open %s: %w", name, err)
	}
	return file, nil
}

// Remove deletes the stored files with the given names. A file that is
// already gone is not an error. It tries every file and returns the first
// error.
func (f *Folder) Remove(names ...string) error {
	var first error
	for _, name := range names {
		path, err := f.path(name)
		if err == nil {
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = fmt.Errorf("partsreceipts: remove %s: %w", name, err)
		}
	}
	return first
}
