package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"garage/internal/partsreceipts"
	"garage/internal/records"
)

// partsReceiptField is the name of the file field on the job form and on a
// job's parts receipts.
const partsReceiptField = "parts_receipt"

// maxUpload is the most one form may send. Each file is at most
// partsreceipts.MaxSize.
const maxUpload = 250 << 20

// maxChosen is the most the browser lets the files on one form add up to.
// It stays under maxUpload, which also counts the form's other fields, so
// the server never refuses a job he typed because of its files.
const maxChosen = 240 << 20

// partsReceiptsSuffix ends the address of a job's parts receipts, after the
// job's address.
const partsReceiptsSuffix = "/parts-receipts"

// partsReceiptFile is the address of a parts receipt's stored file, and
// partsReceiptFilePrefix is that address without the ID.
const (
	partsReceiptFilePrefix = "/parts-receipts/"
	partsReceiptFile       = partsReceiptFilePrefix + "{partsReceipt}"
)

// fileField is the button that picks parts receipts, with what the browser
// needs to check each file before sending: the same limits and reasons as
// the server.
type fileField struct {
	Label       string
	MaxSize     int
	MaxChosen   int
	HEICBrands  string
	Unsupported string
	TooBig      string
	TooMuch     string
	Unreadable  string
}

// newFileField is the file field whose button says "+ " and label.
func newFileField(label string) fileField {
	return fileField{
		Label:       label,
		MaxSize:     partsreceipts.MaxSize,
		MaxChosen:   maxChosen,
		HEICBrands:  partsreceipts.HEICBrands,
		Unsupported: partsreceipts.ReasonUnsupported,
		TooBig:      partsreceipts.ReasonTooBig,
		TooMuch:     fmt.Sprintf("the files on one save can't add up to more than %d MB, so add it later", maxChosen>>20),
		Unreadable:  partsreceipts.ReasonUnreadable,
	}
}

// FileField is the job form's field for parts receipts.
func (*jobForm) FileField() fileField { return newFileField("Parts receipt") }

// partsReceiptsPanel is a job's parts receipts, shown in place of the job
// form. Shown is the one opened full size, or nil for all of them.
type partsReceiptsPanel struct {
	Job records.VehicleJob
	// OnVehicle names the job's vehicle on "All jobs", and is "" on the
	// vehicle's own page.
	OnVehicle string
	List      []records.PartsReceipt
	Shown     *records.PartsReceipt
	// Path is the panel's address, where adding posts. Done leads back to
	// the page it was opened from.
	Path string
	Done string
	// Archived is true when the job's vehicle is archived, so its parts
	// receipts can be looked at but not added or removed.
	Archived bool
	// Skipped says which files the last upload left out, and why.
	Skipped []string
}

// FileField is the panel's field for adding parts receipts.
func (*partsReceiptsPanel) FileField() fileField { return newFileField("Add parts receipts") }

// FileURL is the address of the stored file of the parts receipt with the
// given ID.
func (*partsReceiptsPanel) FileURL(id int64) string {
	return partsReceiptURL(id)
}

func partsReceiptURL(id int64) string {
	return partsReceiptFilePrefix + strconv.FormatInt(id, 10)
}

// partsReceiptsCell is the "Parts receipts" cell of a job row: how many the
// job has, leading to them.
type partsReceiptsCell struct {
	Path     string
	Count    int
	Archived bool
}

// partsReceiptsPath is the address of the parts receipts of the job with
// the given number, as opened from the scope's page.
func (sc jobScope) partsReceiptsPath(number int64) string {
	return sc.jobPath(number) + partsReceiptsSuffix
}

// partsReceiptsCell is the "Parts receipts" cell of a job's row on the
// scope's page. archived is true when the job's vehicle is archived.
func (sc jobScope) partsReceiptsCell(j records.Job, archived bool) partsReceiptsCell {
	return partsReceiptsCell{Path: sc.partsReceiptsPath(j.Number), Count: j.PartsReceipts, Archived: archived}
}

// PartsReceiptsCell is the "Parts receipts" cell of job j's row on the
// vehicle's page.
func (p vehicleJobsPage) PartsReceiptsCell(j records.Job) partsReceiptsCell {
	return p.scope.partsReceiptsCell(j, p.Vehicle.Archived)
}

// PartsReceiptsCell is the "Parts receipts" cell of job j's row on "All
// jobs".
func (p allJobsPage) PartsReceiptsCell(j records.VehicleJob) partsReceiptsCell {
	return p.scope.partsReceiptsCell(j.Job, j.Vehicle.Archived)
}

// partsReceiptRoutes serves the parts receipts of the job at path: on the
// vehicle's page or on "All jobs".
func (s *Server) partsReceiptRoutes(path string) {
	path += partsReceiptsSuffix
	s.mux.Handle("GET "+path, s.signedIn(http.HandlerFunc(s.partsReceiptsPage)))
	s.mux.Handle("POST "+path, s.signedIn(s.changesPartsReceipts(s.addPartsReceipts)))
	s.mux.Handle("GET "+path+"/{partsReceipt}", s.signedIn(http.HandlerFunc(s.partsReceiptPage)))
	s.mux.Handle("GET "+path+"/{partsReceipt}/remove", s.signedIn(http.HandlerFunc(s.removePartsReceiptPage)))
	s.mux.Handle("POST "+path+"/{partsReceipt}/remove", s.signedIn(s.changesPartsReceipts(s.removePartsReceipt)))
}

// parseUpload reads a form that may carry parts receipts. It answers with
// an error and returns false when the form can't be read, which saves
// nothing. The caller removes the uploaded files with doneUpload.
func parseUpload(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	err := r.ParseMultipartForm(8 << 20)
	if err == nil || errors.Is(err, http.ErrNotMultipart) {
		return true
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		http.Error(w, fmt.Sprintf("The files on this save add up to more than %d MB, so the app saved nothing. Go back, attach fewer files, and save again.", maxUpload>>20), http.StatusRequestEntityTooLarge)
		return false
	}
	http.Error(w, "The app could not read this form.", http.StatusBadRequest)
	return false
}

// doneUpload deletes the temporary copies of the uploaded files.
func doneUpload(r *http.Request) {
	if r.MultipartForm != nil {
		r.MultipartForm.RemoveAll()
	}
}

// uploads is the parts receipts the form carries.
func uploads(r *http.Request) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	return r.MultipartForm.File[partsReceiptField]
}

// attachPartsReceipts stores the uploaded files and attaches them to the
// job with the given number, and returns how many it attached. It skips a
// file the app refuses, can't read or can't store, and returns a message for
// each one that names it and says why. It returns ErrArchivedJob or ErrNoJob
// when the job takes no parts receipts.
func (s *Server) attachPartsReceipts(ctx context.Context, number int64, files []*multipart.FileHeader) (int, []string, error) {
	attached := 0
	var skipped []string
	for _, fh := range files {
		name := uploadName(fh.Filename)
		stored, err := s.storePartsReceipt(ctx, name, fh)
		if err == nil {
			err = s.records.AddPartsReceipt(ctx, records.PartsReceipt{Job: number, StoredFile: stored, UploadedName: name})
			if err != nil {
				s.removeFiles(stored.Names()...)
			}
		}
		var problem *partsreceipts.Problem
		switch {
		case err == nil:
			attached++
		case errors.Is(err, records.ErrArchivedJob), errors.Is(err, records.ErrNoJob):
			return attached, skipped, err
		case errors.As(err, &problem):
			skipped = append(skipped, problem.Message)
		default:
			// The job is saved, so the page goes on and says which file
			// is missing.
			slog.Error("a parts receipt could not be stored", "job", number, "err", err)
			skipped = append(skipped, partsreceipts.NotStored(name).Message)
		}
	}
	return attached, skipped, nil
}

// storePartsReceipt checks, converts and stores one uploaded file, and
// returns the stored file and its PDF page count. name is the file's name as uploaded.
func (s *Server) storePartsReceipt(ctx context.Context, name string, fh *multipart.FileHeader) (partsreceipts.StoredFile, error) {
	f, err := fh.Open()
	if err != nil {
		return partsreceipts.StoredFile{}, err
	}
	defer f.Close()
	return s.partsReceiptFiles.Add(ctx, name, f)
}

// uploadName is a file's name as he uploaded it, as the app shows it.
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

// removeFiles deletes stored files whose records are gone. A file it can't
// delete only takes up space, so it is logged and the page goes on.
func (s *Server) removeFiles(files ...string) {
	if err := s.partsReceiptFiles.Remove(files...); err != nil {
		slog.Error("a parts receipt file was left in the parts receipts folder", "err", err)
	}
}

// skippedCookie carries the messages about skipped files across the
// redirect after a save, to the page that shows the result.
const skippedCookie = "garage_skipped"

// keepSkipped puts the messages about skipped files in the browser until the
// next page.
func keepSkipped(w http.ResponseWriter, skipped []string) {
	value := url.QueryEscape(strings.Join(skipped, "\n"))
	// A cookie holds about 4 KB, so very long lists lose their end.
	for len(value) > 3000 && len(skipped) > 1 {
		skipped = skipped[:len(skipped)-1]
		value = url.QueryEscape(strings.Join(skipped, "\n") + "\nSome other files were skipped too.")
	}
	if len(skipped) == 0 || len(value) > 3000 {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: skippedCookie, Value: value, Path: "/", MaxAge: 300, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// takeSkipped returns the messages about skipped files that the last save
// left, and clears them.
func takeSkipped(w http.ResponseWriter, r *http.Request) []string {
	c, err := r.Cookie(skippedCookie)
	if err != nil {
		return nil
	}
	http.SetCookie(w, &http.Cookie{Name: skippedCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	text, err := url.QueryUnescape(c.Value)
	if err != nil || text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// panelPath is the address of the job's parts receipts, as opened from the
// page its row is on.
func (j openJob) panelPath() string { return j.scope.partsReceiptsPath(j.Number) }

// showPanel shows the job's parts receipts in place of the job form, with
// shown opened full size, or all of them when shown is nil. skipped says
// which files were just left out, and is nil after a redirect, when the
// browser carries them.
func (s *Server) showPanel(w http.ResponseWriter, r *http.Request, status int, j openJob, shown *records.PartsReceipt, skipped []string) {
	list, err := s.records.PartsReceipts(r.Context(), j.Number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if skipped == nil {
		skipped = takeSkipped(w, r)
	}
	panel := &partsReceiptsPanel{
		Job:       j.VehicleJob,
		OnVehicle: j.scope.onVehicle(j.Vehicle),
		List:      list,
		Shown:     shown,
		Path:      j.panelPath(),
		Done:      j.scope.back(),
		Archived:  j.Vehicle.Archived,
		Skipped:   skipped,
	}
	j.render(s, w, r, status, partsReceiptsEntry(panel))
}

// partsReceiptsPage shows the job's parts receipts.
func (s *Server) partsReceiptsPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	s.showPanel(w, r, http.StatusOK, j, nil, nil)
}

// partsReceiptPage shows one of the job's parts receipts full size.
func (s *Server) partsReceiptPage(w http.ResponseWriter, r *http.Request) {
	j, p, ok := s.pickedJobPartsReceipt(w, r)
	if !ok {
		return
	}
	s.showPanel(w, r, http.StatusOK, j, &p, nil)
}

// pickedPartsReceipt reads the parts receipt named in the address. It
// answers 404 and returns false when there is no such parts receipt.
func (s *Server) pickedPartsReceipt(w http.ResponseWriter, r *http.Request) (records.PartsReceipt, bool) {
	id, err := strconv.ParseInt(r.PathValue("partsReceipt"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return records.PartsReceipt{}, false
	}
	p, err := s.records.PartsReceipt(r.Context(), id)
	if errors.Is(err, records.ErrNoPartsReceipt) {
		http.NotFound(w, r)
		return records.PartsReceipt{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return records.PartsReceipt{}, false
	}
	return p, true
}

// pickedJobPartsReceipt reads the job and the parts receipt named in the
// address. It answers 404 and returns false unless the parts receipt is on
// that job.
func (s *Server) pickedJobPartsReceipt(w http.ResponseWriter, r *http.Request) (openJob, records.PartsReceipt, bool) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return j, records.PartsReceipt{}, false
	}
	p, ok := s.pickedPartsReceipt(w, r)
	if !ok {
		return j, p, false
	}
	if p.Job != j.Number {
		http.NotFound(w, r)
		return j, p, false
	}
	return j, p, true
}

// addPartsReceipts attaches the uploaded files to the job and goes back to
// its parts receipts. When it attaches none and leaves some out, it shows
// the parts receipts again with why, as a refused form.
func (s *Server) addPartsReceipts(w http.ResponseWriter, r *http.Request) {
	if !parseUpload(w, r) {
		return
	}
	defer doneUpload(r)
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	if j.Vehicle.Archived {
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	}
	attached, skipped, err := s.attachPartsReceipts(r.Context(), j.Number, uploads(r))
	switch {
	case errors.Is(err, records.ErrArchivedJob):
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	case errors.Is(err, records.ErrNoJob):
		http.NotFound(w, r)
		return
	case attached == 0 && len(skipped) > 0:
		s.showPanel(w, r, http.StatusUnprocessableEntity, j, nil, skipped)
		return
	}
	keepSkipped(w, skipped)
	http.Redirect(w, r, j.panelPath(), http.StatusSeeOther)
}

// removePartsReceiptPage asks to confirm removing a parts receipt, in place
// of the job form.
func (s *Server) removePartsReceiptPage(w http.ResponseWriter, r *http.Request) {
	j, p, ok := s.pickedJobPartsReceipt(w, r)
	if !ok {
		return
	}
	if j.Vehicle.Archived {
		j.closed(s, w, r, http.StatusOK)
		return
	}
	ask := fmt.Sprintf("Remove the parts receipt %s from job %d?", p.UploadedName, j.Number)
	action := fmt.Sprintf("%s/%d/remove", j.panelPath(), p.ID)
	j.render(s, w, r, http.StatusOK, questionEntry(&jobQuestion{Ask: ask, Action: action, Cancel: j.panelPath(), Button: "Remove parts receipt"}))
}

// removePartsReceipt removes a parts receipt and its file, and goes back to
// the job's parts receipts.
func (s *Server) removePartsReceipt(w http.ResponseWriter, r *http.Request) {
	j, p, ok := s.pickedJobPartsReceipt(w, r)
	if !ok {
		return
	}
	err := s.records.RemovePartsReceipt(r.Context(), p.ID)
	switch {
	case errors.Is(err, records.ErrArchivedJob):
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	case errors.Is(err, records.ErrNoPartsReceipt):
	case err != nil:
		s.fail(w, r, err)
		return
	default:
		s.removeFiles(p.Names()...)
	}
	http.Redirect(w, r, j.panelPath(), http.StatusSeeOther)
}

// servePartsReceipt sends a parts receipt's stored file.
func (s *Server) servePartsReceipt(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pickedPartsReceipt(w, r)
	if !ok {
		return
	}
	name, contentType := p.StoredName, "image/jpeg"
	if value := r.URL.Query().Get("page"); value != "" {
		page, err := strconv.Atoi(value)
		if err != nil || page < 1 || page > p.PictureCount() {
			http.NotFound(w, r)
			return
		}
		name = p.PictureName(page)
	} else if p.PDFPages > 0 {
		contentType = "application/pdf"
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": p.UploadedName}))
	}
	f, err := s.partsReceiptFiles.Open(name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, "", info.ModTime(), f)
}
