package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
// partsreceipts.MaxSize, and the browser checks that before sending.
const maxUpload = 250 << 20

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

// partsReceiptsCell is the "Parts receipts" cell of a job row: how many the
// job has, leading to them.
type partsReceiptsCell struct {
	Path     string
	Count    int
	Archived bool
}

// PartsReceiptsCell is the "Parts receipts" cell of job j's row on the
// vehicle's page.
func (p vehicleJobsPage) PartsReceiptsCell(j records.Job) partsReceiptsCell {
	sc := jobScope{vehicle: p.Vehicle}
	return partsReceiptsCell{Path: sc.jobPath(j.Number) + "/parts-receipts", Count: j.PartsReceipts, Archived: p.Vehicle.Archived}
}

// PartsReceiptsCell is the "Parts receipts" cell of job j's row on "All
// jobs".
func (allJobsPage) PartsReceiptsCell(j records.VehicleJob) partsReceiptsCell {
	return partsReceiptsCell{Path: jobScope{}.jobPath(j.Number) + "/parts-receipts", Count: j.PartsReceipts, Archived: j.Vehicle.Archived}
}

// partsReceiptRoutes serves a job's parts receipts, at the job's address on
// the vehicle's page and on "All jobs", and each stored file.
func (s *Server) partsReceiptRoutes(path string) {
	path += "/parts-receipts"
	s.mux.Handle("GET "+path, s.signedIn(http.HandlerFunc(s.partsReceiptsPage)))
	s.mux.Handle("POST "+path, s.signedIn(http.HandlerFunc(s.addPartsReceipts)))
	s.mux.Handle("GET "+path+"/{partsReceipt}", s.signedIn(http.HandlerFunc(s.partsReceiptPage)))
	s.mux.Handle("GET "+path+"/{partsReceipt}/remove", s.signedIn(http.HandlerFunc(s.removePartsReceiptPage)))
	s.mux.Handle("POST "+path+"/{partsReceipt}/remove", s.signedIn(http.HandlerFunc(s.removePartsReceipt)))
}

// partsReceiptFile is the address of a parts receipt's stored file.
const partsReceiptFile = "/parts-receipts/{partsReceipt}"

// parseUpload reads a form that may carry parts receipts. It answers 400 and
// returns false when the form can't be read. The caller removes the
// uploaded files with doneUpload.
func parseUpload(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	err := r.ParseMultipartForm(8 << 20)
	if err == nil || errors.Is(err, http.ErrNotMultipart) {
		return true
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		http.Error(w, "These files are too big to send at once. Attach fewer at a time.", http.StatusRequestEntityTooLarge)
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

// attach stores the uploaded files and attaches them to the job with the
// given number. It skips a file the app refuses or can't read, and returns
// a message for each one that names it and says why.
func (s *Server) attach(ctx context.Context, number int64, files []*multipart.FileHeader) ([]string, error) {
	var skipped []string
	for _, fh := range files {
		name := uploadName(fh.Filename)
		stored, err := s.store(ctx, fh)
		var problem *partsreceipts.Problem
		if errors.As(err, &problem) {
			skipped = append(skipped, fmt.Sprintf("Skipped %s: %s.", name, problem.Reason))
			continue
		}
		if err != nil {
			return skipped, err
		}
		if err := s.records.AddPartsReceipt(ctx, number, stored, name); err != nil {
			s.removeFiles(stored)
			return skipped, err
		}
	}
	return skipped, nil
}

// store checks, converts and stores one uploaded file, and returns the name
// it is stored under.
func (s *Server) store(ctx context.Context, fh *multipart.FileHeader) (string, error) {
	if fh.Size > partsreceipts.MaxSize {
		return "", partsreceipts.TooBig
	}
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	return s.files.Add(ctx, f)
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
// delete is only taken up space, so it is logged and the page goes on.
func (s *Server) removeFiles(files ...string) {
	if err := s.files.Remove(files...); err != nil {
		slog.Error("a parts receipt file was left in the receipts folder", "err", err)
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
func (j openJob) panelPath() string { return j.path() + "/parts-receipts" }

// showPanel shows the job's parts receipts in place of the job form, with
// shown opened full size, or all of them when shown is nil.
func (s *Server) showPanel(w http.ResponseWriter, r *http.Request, j openJob, shown *records.PartsReceipt) {
	list, err := s.records.PartsReceipts(r.Context(), j.Number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	panel := &partsReceiptsPanel{
		Job:       j.VehicleJob,
		OnVehicle: j.scope.onVehicle(j.Vehicle),
		List:      list,
		Shown:     shown,
		Path:      j.panelPath(),
		Done:      j.scope.back(),
		Archived:  j.Vehicle.Archived,
		Skipped:   takeSkipped(w, r),
	}
	j.render(s, w, r, http.StatusOK, partsReceiptsEntry(panel))
}

// partsReceiptsPage shows the job's parts receipts.
func (s *Server) partsReceiptsPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	s.showPanel(w, r, j, nil)
}

// partsReceiptPage shows one of the job's parts receipts full size.
func (s *Server) partsReceiptPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	p, ok := s.pickedPartsReceipt(w, r, j.Number)
	if !ok {
		return
	}
	s.showPanel(w, r, j, &p)
}

// pickedPartsReceipt reads the parts receipt named in the address. With a job
// number other than 0, it must be on that job. It answers 404 and returns
// false when there is no such parts receipt.
func (s *Server) pickedPartsReceipt(w http.ResponseWriter, r *http.Request, number int64) (records.PartsReceipt, bool) {
	id, err := strconv.ParseInt(r.PathValue("partsReceipt"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return records.PartsReceipt{}, false
	}
	p, err := s.records.PartsReceipt(r.Context(), id)
	if errors.Is(err, records.ErrNoPartsReceipt) || (err == nil && number != 0 && p.Job != number) {
		http.NotFound(w, r)
		return records.PartsReceipt{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return records.PartsReceipt{}, false
	}
	return p, true
}

// addPartsReceipts attaches the uploaded files to the job, and goes back to
// its parts receipts.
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
	skipped, err := s.attach(r.Context(), j.Number, uploads(r))
	if errors.Is(err, records.ErrArchivedJob) {
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	}
	if err != nil && !errors.Is(err, records.ErrNoJob) {
		s.fail(w, r, err)
		return
	}
	keepSkipped(w, skipped)
	http.Redirect(w, r, j.panelPath(), http.StatusSeeOther)
}

// removePartsReceiptPage asks to confirm removing a parts receipt, in place
// of the job form.
func (s *Server) removePartsReceiptPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	p, ok := s.pickedPartsReceipt(w, r, j.Number)
	if !ok {
		return
	}
	if j.Vehicle.Archived {
		j.closed(s, w, r, http.StatusOK)
		return
	}
	ask := fmt.Sprintf("Remove the parts receipt %s from job %d?", p.Name, j.Number)
	action := fmt.Sprintf("%s/%d/remove", j.panelPath(), p.ID)
	j.render(s, w, r, http.StatusOK, questionEntry(&jobQuestion{Ask: ask, Action: action, Cancel: j.panelPath(), Button: "Remove parts receipt"}))
}

// removePartsReceipt removes a parts receipt and its file, and goes back to
// the job's parts receipts.
func (s *Server) removePartsReceipt(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	p, ok := s.pickedPartsReceipt(w, r, j.Number)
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
		s.removeFiles(p.File)
	}
	http.Redirect(w, r, j.panelPath(), http.StatusSeeOther)
}

// servePartsReceipt sends a parts receipt's stored file.
func (s *Server) servePartsReceipt(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pickedPartsReceipt(w, r, 0)
	if !ok {
		return
	}
	f, err := s.files.Open(p.File)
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
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
