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

// jobForm is the form for logging a job, above the picked vehicle's jobs.
type jobForm struct {
	Action  string
	Message string
	Job     records.TypedJob
	// Picker is true for the form on "All jobs", which has a vehicle
	// picker. Vehicle is the picked vehicle's ID, or 0 for none.
	Picker  bool
	Vehicle int64
	// Focus names the field the page puts the cursor in: "vehicle",
	// "service" or none.
	Focus string
	// SpentTyped and ChargedTyped are true once the mechanic has typed in
	// that amount, so the browser stops filling it in from the services.
	SpentTyped   bool
	ChargedTyped bool
	// Removed is the services taken off the price list. They are not
	// suggested, and typing one still fills in its amounts.
	Removed []records.Service

	// Number is the job being edited, or 0 for a new job. Cancel is where
	// the form's Cancel leads when editing.
	Number int64
	Cancel string
	// Ask is set when the form asks to confirm deleting job Number instead
	// of showing its fields. It names the job.
	Ask string
	// Closed is set when the job's vehicle is archived. The form then shows
	// only Message and Cancel.
	Closed bool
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
	saved, _ := strconv.ParseInt(q.Get("saved"), 10, 64)
	s.renderJobs(w, r, http.StatusOK, sc, form, saved)
}

// renderJobs shows the scope's page, with its jobs under the job form. saved
// is the number of a job just saved, or 0.
func (s *Server) renderJobs(w http.ResponseWriter, r *http.Request, status int, sc jobScope, form *jobForm, saved int64) {
	form.Picker = sc.picker()
	page := vehiclesPage{JobForm: form, Saved: deletedMessage(r)}
	if err := sc.fill(r.Context(), s.records, &page, saved); err != nil {
		s.fail(w, r, err)
		return
	}
	var ok bool
	if page.PriceList, ok = s.jobFormServices(w, r, form); !ok {
		return
	}
	s.renderVehicles(w, r, status, page)
}

// addJob saves a job from the scope's form: on the vehicle whose page it is,
// or on the vehicle picked on "All jobs".
func (s *Server) addJob(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The app could not read this form.", http.StatusBadRequest)
		return
	}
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
		s.renderJobs(w, r, http.StatusUnprocessableEntity, sc, form, 0)
		return
	case errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.keepDate(w, form.Job.Date)
	http.Redirect(w, r, sc.back()+"?saved="+strconv.FormatInt(number, 10), http.StatusSeeOther)
}

// jobFormServices returns the price list the job form suggests, and puts
// the removed services in form. It answers with an error page and returns
// false when they can't be read.
func (s *Server) jobFormServices(w http.ResponseWriter, r *http.Request, form *jobForm) ([]records.Service, bool) {
	services, err := s.records.Services(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	if form.Removed, err = s.records.RemovedServices(r.Context()); err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	return services, true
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

// jobRoutes serves "Edit" and "Delete" on each job row. Each has an address
// on the vehicle's page and one on "All jobs", and leads back to the page it
// was opened from.
func (s *Server) jobRoutes() {
	for _, path := range []string{"/vehicles/{id}/jobs/{number}", "/jobs/{number}"} {
		s.mux.Handle("GET "+path+"/edit", s.signedIn(http.HandlerFunc(s.editJobPage)))
		s.mux.Handle("POST "+path, s.signedIn(http.HandlerFunc(s.editJob)))
		s.mux.Handle("GET "+path+"/delete", s.signedIn(http.HandlerFunc(s.deleteJobPage)))
		s.mux.Handle("POST "+path+"/delete", s.signedIn(http.HandlerFunc(s.deleteJob)))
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

// render shows the page the job was opened from, with form above its jobs.
func (j openJob) render(s *Server, w http.ResponseWriter, r *http.Request, status int, form *jobForm) {
	form.Number, form.Cancel = j.Number, j.scope.back()
	s.renderJobs(w, r, status, j.scope, form, 0)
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
	j.render(s, w, r, http.StatusOK, form)
}

// editJob saves the edited job. On "All jobs" the picker can move it to
// another vehicle.
func (s *Server) editJob(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The app could not read this form.", http.StatusBadRequest)
		return
	}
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
		j.render(s, w, r, http.StatusUnprocessableEntity, form)
		return
	case errors.Is(err, records.ErrNoJob), errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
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
	j.render(s, w, r, http.StatusOK, &jobForm{Action: j.path() + "/delete", Ask: ask})
}

// closed shows that the job can't change because its vehicle is archived.
// Its rows have no "Edit" or "Delete", so only a page opened before the
// archive leads here.
func (j openJob) closed(s *Server, w http.ResponseWriter, r *http.Request, status int) {
	j.render(s, w, r, status, &jobForm{Closed: true, Message: records.ErrArchivedJob.Message})
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	err := s.records.DeleteJob(r.Context(), j.Number)
	if errors.Is(err, records.ErrArchivedJob) {
		j.closed(s, w, r, http.StatusUnprocessableEntity)
		return
	}
	if err != nil && !errors.Is(err, records.ErrNoJob) {
		s.fail(w, r, err)
		return
	}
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
