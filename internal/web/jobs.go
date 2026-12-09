package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"garage/internal/records"
)

// jobForm is the form to log a new job or edit one, above a job screen's
// jobs.
type jobForm struct {
	Action  string
	Message string
	Job     records.TypedJob
	// Picker is true for the form on "All jobs", which has a vehicle
	// picker. Vehicle is the picked vehicle's ID, or 0 for none. Pickable
	// is the vehicles the picker offers by customer, which leaves archived
	// vehicles out.
	Picker   bool
	Vehicle  int64
	Pickable []records.Customer
	// Focus names the field the page puts the cursor in: "vehicle",
	// "service" or none.
	Focus string
	// SpentTyped and ChargedTyped are true once the mechanic has typed in
	// that amount, so the browser stops filling it in from the services.
	SpentTyped   bool
	ChargedTyped bool
	// PriceList is the services the form suggests. Removed is the services
	// taken off the price list. They are not suggested, and typing one
	// still fills in its amounts.
	PriceList []records.Service
	Removed   []records.Service
	// Odometer is the vehicle's latest reading, which the odometer field
	// shows as a hint. It is blank on "All jobs".
	Odometer records.Odometer
	// Saved is the message about a job just saved or deleted, or "".
	Saved string
	// Skipped says which parts receipts the last save left out, and why.
	Skipped []string

	// Number is the job being edited, or 0 for a new job. Cancel is where
	// the form's Cancel leads when editing.
	Number int64
	Cancel string
}

// jobQuestion asks whether to delete a job or remove one of its parts
// receipts, in place of the job form. Ask names what goes, Action is where
// the button posts, Button is what it says, and Cancel is where Cancel
// leads.
type jobQuestion struct {
	Ask    string
	Action string
	Button string
	Cancel string
}

// archivedNotice says, in place of the job form, that the vehicle is
// archived. Message is why something he sent was refused, or "" when he
// sent nothing. Cancel is where Cancel leads, or "" for no Cancel.
type archivedNotice struct {
	Message string
	Cancel  string
}

// jobEntry is what a job screen shows above its jobs: the job form, the
// question before deleting a job or removing a parts receipt, the archived
// notice, or a job's parts receipts. Exactly one is set, so build it with
// formEntry, questionEntry, noticeEntry or partsReceiptsEntry.
type jobEntry struct {
	Form          *jobForm
	Question      *jobQuestion
	Notice        *archivedNotice
	PartsReceipts *partsReceiptsPanel
}

func formEntry(f *jobForm) jobEntry                     { return jobEntry{Form: f} }
func questionEntry(q *jobQuestion) jobEntry             { return jobEntry{Question: q} }
func noticeEntry(n *archivedNotice) jobEntry            { return jobEntry{Notice: n} }
func partsReceiptsEntry(p *partsReceiptsPanel) jobEntry { return jobEntry{PartsReceipts: p} }

// vehicleJobsPage is one vehicle's page: Entry above the vehicle's jobs.
type vehicleJobsPage struct {
	shellPage
	vehicleList
	Vehicle records.Vehicle
	Jobs    records.JobList
	Entry   jobEntry
	// SavedNumber is the number of a job just saved, whose row the page
	// highlights, or 0.
	SavedNumber int64

	scope jobScope
}

// allJobsPage is "All jobs": Entry above every job on every vehicle.
type allJobsPage struct {
	shellPage
	vehicleList
	Jobs  records.EveryJob
	Entry jobEntry
	// SavedNumber is the number of a job just saved, whose row the page
	// highlights, or 0.
	SavedNumber int64

	scope jobScope
}

// jobFormFrom reads the job form as the mechanic sent it to action. The
// request's form must already be parsed.
func jobFormFrom(r *http.Request, action string) *jobForm {
	return &jobForm{
		Action: action,
		Job: records.TypedJob{
			Date:     r.PostFormValue("date"),
			Services: r.PostForm["service"],
			Odometer: r.PostFormValue("odometer"),
			Spent:    r.PostFormValue("spent"),
			Charged:  r.PostFormValue("charged"),
			Note:     r.PostFormValue("note"),
		},
		SpentTyped:   r.PostFormValue("spent_typed") != "",
		ChargedTyped: r.PostFormValue("charged_typed") != "",
	}
}

// jobsPage shows a vehicle's page or "All jobs": an empty job form above the
// scope's jobs. After a save the address carries the saved job's number,
// which the page highlights.
func (s *Server) jobsPage(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.jobScope(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	form := sc.newForm(q)
	form.Job.Date = s.startDate(r)
	form.Skipped = takeSkipped(w, r)
	saved, _ := strconv.ParseInt(q.Get("saved"), 10, 64)
	s.renderJobs(w, r, http.StatusOK, sc, sc.entry(form), saved)
}

// renderJobs shows the scope's page, with its jobs under entry. saved is the
// number of a job just saved, or 0.
func (s *Server) renderJobs(w http.ResponseWriter, r *http.Request, status int, sc jobScope, entry jobEntry, saved int64) {
	list, ok := s.vehicleList(w, r, sc.vehicle, sc.everyVehicle())
	if !ok {
		return
	}
	if form := entry.Form; form != nil {
		form.Saved = deletedMessage(r)
		if form.Picker = sc.picker(); form.Picker {
			form.Pickable = pickable(list.Customers)
		}
		if !s.jobFormServices(w, r, form) {
			return
		}
	}
	name, page, err := sc.page(r.Context(), s.records, list, entry, saved)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, status, name, page)
}

// pickable is the vehicles the picker offers, by customer. It leaves out
// archived vehicles, and a customer with no other vehicle.
func pickable(customers []records.Customer) []records.Customer {
	var offered []records.Customer
	for _, c := range customers {
		takes := records.Customer{Name: c.Name}
		for _, v := range c.Vehicles {
			if !v.Archived {
				takes.Vehicles = append(takes.Vehicles, v)
			}
		}
		if takes.Vehicles != nil {
			offered = append(offered, takes)
		}
	}
	return offered
}

// addJob saves a job from the scope's form: on the vehicle whose page it is,
// or on the vehicle picked on "All jobs".
func (s *Server) addJob(w http.ResponseWriter, r *http.Request) {
	if !parseUpload(w, r) {
		return
	}
	defer doneUpload(r)
	sc, ok := s.jobScope(w, r)
	if !ok {
		return
	}
	form, err := sc.sentForm(r, sc.action())
	var number int64
	if err == nil {
		number, err = s.records.AddJob(r.Context(), form.Vehicle, form.Job)
	}
	switch {
	case sc.refuse(form, err):
		askToAttachAgain(r, form)
		s.renderJobs(w, r, http.StatusUnprocessableEntity, sc, sc.entry(form), 0)
		return
	case errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.keepDate(w, form.Job.Date)
	if !s.attachFromJobForm(w, r, number) {
		return
	}
	http.Redirect(w, r, sc.back()+"?saved="+strconv.FormatInt(number, 10), http.StatusSeeOther)
}

// jobFormServices puts in form the price list it suggests and the removed
// services. It answers with an error page and returns false when they can't
// be read.
func (s *Server) jobFormServices(w http.ResponseWriter, r *http.Request, form *jobForm) bool {
	var err error
	if form.PriceList, err = s.records.Services(r.Context()); err != nil {
		s.fail(w, r, err)
		return false
	}
	if form.Removed, err = s.records.RemovedServices(r.Context()); err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// dateCookie holds the date of the last job this browser saved and the day
// it was saved on, as "2026-11-03_2026-11-21". Every job form starts on that
// date until the app's day ends, so a day of past jobs on several vehicles
// needs the date set once.
const dateCookie = "garage_job_date"

// keepDate remembers the date of a job just saved. typed is the date as the
// form sent it, which the save checked.
func (s *Server) keepDate(w http.ResponseWriter, typed string) {
	today := s.clock.Now().Format(records.DateLayout)
	http.SetCookie(w, &http.Cookie{
		Name:     dateCookie,
		Value:    strings.TrimSpace(typed) + "_" + today,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// startDate is the date a job form starts on: the date of the last job this
// browser saved today, or else today.
func (s *Server) startDate(r *http.Request) string {
	today := s.clock.Now().Format(records.DateLayout)
	c, err := r.Cookie(dateCookie)
	if err != nil {
		return today
	}
	date, day, _ := strings.Cut(c.Value, "_")
	if _, err := time.Parse(records.DateLayout, date); err != nil || day != today {
		return today
	}
	return date
}

// jobRoutes serves "Customer receipt", "Edit" and "Delete" on each job row.
// Each has an address on the vehicle's page and one on "All jobs", and leads
// back to the page it was opened from.
func (s *Server) jobRoutes() {
	for _, path := range []string{"/vehicles/{id}/jobs/{number}", "/jobs/{number}"} {
		s.mux.Handle("GET "+path+"/customer-receipt", s.signedIn(http.HandlerFunc(s.customerReceiptPage)))
		s.mux.Handle("GET "+path+"/edit", s.signedIn(http.HandlerFunc(s.editJobPage)))
		s.mux.Handle("POST "+path, s.signedIn(s.changesPartsReceipts(s.editJob)))
		s.mux.Handle("GET "+path+"/delete", s.signedIn(http.HandlerFunc(s.deleteJobPage)))
		s.mux.Handle("POST "+path+"/delete", s.signedIn(s.changesPartsReceipts(s.deleteJob)))
		s.partsReceiptRoutes(path)
	}
	s.mux.Handle("GET "+partsReceiptFile, s.signedIn(http.HandlerFunc(s.servePartsReceipt)))
}

// attachFromJobForm attaches the parts receipts sent with the job form to
// the job just saved, and keeps the messages about skipped files for the
// next page. A file it can't attach is skipped with a message, as the job is
// saved. It answers with an error page and returns false only when the job
// takes no parts receipts, which a save that just worked rules out.
func (s *Server) attachFromJobForm(w http.ResponseWriter, r *http.Request, number int64) bool {
	_, skipped, err := s.attachPartsReceipts(r.Context(), number, uploads(r))
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	keepSkipped(w, skipped)
	return true
}

// askToAttachAgain adds to a refused form's message that the files sent with
// it were not kept, since a browser can't fill a file field in again.
func askToAttachAgain(r *http.Request, form *jobForm) {
	if n := len(uploads(r)); n > 0 {
		form.Message += " Attach the parts receipts again."
	}
}

// openJob is a job opened from one of its rows, and the scope of the page
// that row is on.
type openJob struct {
	records.VehicleJob
	scope jobScope
}

// path is the job's address on the page its row is on.
func (j openJob) path() string { return j.scope.jobPath(j.Number) }

// pickedJob reads the job named in the address. On a vehicle's page the job
// must be on that vehicle. It answers 404 and returns false when there is
// no such job.
func (s *Server) pickedJob(w http.ResponseWriter, r *http.Request) (openJob, bool) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return openJob{}, false
	}
	j, err := s.records.Job(r.Context(), number)
	if errors.Is(err, records.ErrNoJob) {
		http.NotFound(w, r)
		return openJob{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return openJob{}, false
	}
	sc, ok := jobScopeOf(r, j)
	if !ok {
		http.NotFound(w, r)
		return openJob{}, false
	}
	return openJob{VehicleJob: j, scope: sc}, true
}

// render shows the page the job was opened from, with entry above its jobs.
func (j openJob) render(s *Server, w http.ResponseWriter, r *http.Request, status int, entry jobEntry) {
	s.renderJobs(w, r, status, j.scope, entry, 0)
}

// editing is form as the entry that edits the job.
func (j openJob) editing(form *jobForm) jobEntry {
	form.Number, form.Cancel = j.Number, j.scope.back()
	return j.scope.entry(form)
}

// editJobPage opens the job in the job form, with its saved amounts counted
// as typed, so that adding a service leaves them alone.
func (s *Server) editJobPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	if j.Vehicle.Archived {
		j.closed(s, w, r, http.StatusOK)
		return
	}
	form := &jobForm{Action: j.path(), Job: j.Typed(), Vehicle: j.Vehicle.ID, SpentTyped: true, ChargedTyped: true, Focus: "service"}
	j.render(s, w, r, http.StatusOK, j.editing(form))
}

// editJob saves the edited job. On "All jobs" the picker can move it to
// another vehicle.
func (s *Server) editJob(w http.ResponseWriter, r *http.Request) {
	if !parseUpload(w, r) {
		return
	}
	defer doneUpload(r)
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	form, err := j.scope.sentForm(r, j.path())
	switch {
	case j.Vehicle.Archived:
		// Records refuses this too. Checking it first means a mistake on
		// the form or an empty picker can't hide why the job can't change.
		err = records.ErrArchivedJob
	case err == nil:
		err = s.records.EditJob(r.Context(), j.Number, form.Vehicle, form.Job)
	}
	switch {
	case errors.Is(err, records.ErrArchivedJob):
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	case j.scope.refuse(form, err):
		askToAttachAgain(r, form)
		j.render(s, w, r, http.StatusUnprocessableEntity, j.editing(form))
		return
	case errors.Is(err, records.ErrNoJob), errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if !s.attachFromJobForm(w, r, j.Number) {
		return
	}
	http.Redirect(w, r, j.scope.back()+"?saved="+strconv.FormatInt(j.Number, 10), http.StatusSeeOther)
}

// deleteJobPage asks to confirm deleting the job, in place of the job form.
func (s *Server) deleteJobPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	if j.Vehicle.Archived {
		j.closed(s, w, r, http.StatusOK)
		return
	}
	ask := fmt.Sprintf("Delete job %d from %s%s: %s?", j.Number, j.Date.Format("Jan 2, 2006"), j.scope.onVehicle(j.Vehicle), j.Work())
	j.render(s, w, r, http.StatusOK, questionEntry(&jobQuestion{Ask: ask, Action: j.path() + "/delete", Button: "Delete job", Cancel: j.scope.back()}))
}

// closed shows that the job can't change because its vehicle is archived.
// Its rows have no "Edit" or "Delete", so only a page opened before the
// archive leads here.
func (j openJob) closed(s *Server, w http.ResponseWriter, r *http.Request, status int) {
	j.render(s, w, r, status, j.scope.notice(records.ErrArchivedJob.Message))
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	files, err := s.records.DeleteJob(r.Context(), j.Number)
	if errors.Is(err, records.ErrArchivedJob) {
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	}
	if err != nil && !errors.Is(err, records.ErrNoJob) {
		s.fail(w, r, err)
		return
	}
	s.removeFiles(files...)
	http.Redirect(w, r, j.scope.back()+"?deleted="+strconv.FormatInt(j.Number, 10), http.StatusSeeOther)
}

// deletedMessage is the message after a delete, whose job number the
// address carries, or "".
func deletedMessage(r *http.Request) string {
	n, err := strconv.ParseInt(r.URL.Query().Get("deleted"), 10, 64)
	if err != nil || r.Method != http.MethodGet {
		return ""
	}
	return fmt.Sprintf("Deleted job %d.", n)
}
