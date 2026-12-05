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

func jobsPath(vehicleID int64) string { return vehiclePath(vehicleID) + "/jobs" }

// vehiclePage shows the picked vehicle with an empty job form. After a save
// the address carries the saved job's number, which the page highlights.
func (s *Server) vehiclePage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	form := &jobForm{Action: jobsPath(v.ID)}
	form.Job.Date = s.startDate(r)
	saved, _ := strconv.ParseInt(r.URL.Query().Get("saved"), 10, 64)
	s.renderVehicle(w, r, http.StatusOK, v, form, saved)
}

// renderVehicle shows the picked vehicle with its jobs under the job form.
// saved is the number of a job just saved, or 0.
func (s *Server) renderVehicle(w http.ResponseWriter, r *http.Request, status int, v records.Vehicle, form *jobForm, saved int64) {
	jobs, err := s.records.JobsOf(r.Context(), v.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services, ok := s.priceLists(w, r, form)
	if !ok {
		return
	}
	page := vehiclesPage{Picked: v, Jobs: jobs, JobForm: form, PriceList: services}
	for _, j := range jobs.Jobs {
		if j.Number == saved {
			page.SavedNumber = j.Number
			page.Saved = fmt.Sprintf("Saved job %d: %s.", j.Number, j.Work())
		}
	}
	if page.Saved == "" {
		page.Saved = deletedMessage(r)
	}
	if page.Saved != "" || form.Message != "" {
		form.Focus = "service"
	}
	s.renderVehicles(w, r, status, page)
}

func (s *Server) addJob(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The app could not read this form.", http.StatusBadRequest)
		return
	}
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	form := jobFormFrom(r, jobsPath(v.ID))
	number, err := s.records.AddJob(r.Context(), v.ID, form.Job)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		form.Message = problem.Message
		s.renderVehicle(w, r, http.StatusUnprocessableEntity, v, form, 0)
		return
	case errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.keepDate(w, form.Job.Date)
	http.Redirect(w, r, vehiclePath(v.ID)+"?saved="+strconv.FormatInt(number, 10), http.StatusSeeOther)
}

// allJobsPage shows "All jobs": the job form with a vehicle picker, and
// every job on every vehicle by month. After a save the address carries the
// saved job's number, which the page highlights, and the picker starts on no
// vehicle, ready for the next one. After adding a vehicle from the picker
// the address carries its ID, and the picker starts on it.
func (s *Server) allJobsPage(w http.ResponseWriter, r *http.Request) {
	form := &jobForm{Action: "/jobs", Picker: true}
	form.Job.Date = s.startDate(r)
	q := r.URL.Query()
	saved, _ := strconv.ParseInt(q.Get("saved"), 10, 64)
	if saved != 0 {
		form.Focus = "vehicle"
	}
	// A vehicle just added from the picker comes back picked, ready for its
	// first job.
	if form.Vehicle, _ = strconv.ParseInt(q.Get("vehicle"), 10, 64); form.Vehicle != 0 {
		form.Focus = "service"
	}
	s.renderAllJobs(w, r, http.StatusOK, form, saved)
}

// renderAllJobs shows "All jobs" under the job form. saved is the number of
// a job just saved, or 0.
func (s *Server) renderAllJobs(w http.ResponseWriter, r *http.Request, status int, form *jobForm, saved int64) {
	all, err := s.records.AllJobs(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services, ok := s.priceLists(w, r, form)
	if !ok {
		return
	}
	page := vehiclesPage{AllOpen: true, AllJobs: all, JobForm: form, PriceList: services, Saved: deletedMessage(r)}
	for _, m := range all.Months {
		for _, j := range m.Jobs {
			if j.Number == saved {
				page.SavedNumber = j.Number
				page.Saved = fmt.Sprintf("Saved job %d on the %s: %s.", j.Number, j.Vehicle.Name(), j.Work())
			}
		}
	}
	s.renderVehicles(w, r, status, page)
}

// priceLists returns the price list for the job form, and puts the removed
// services in form. It answers with an error page and returns false when
// they can't be read.
func (s *Server) priceLists(w http.ResponseWriter, r *http.Request, form *jobForm) ([]records.Service, bool) {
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

// addJobOnAllJobs saves a job from the form on "All jobs", on the vehicle
// picked there.
func (s *Server) addJobOnAllJobs(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The app could not read this form.", http.StatusBadRequest)
		return
	}
	form := jobFormFrom(r, "/jobs")
	form.Picker = true
	picked := r.PostFormValue("vehicle")
	number, err := s.records.AddJobOnPicked(r.Context(), picked, form.Job)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		form.Message = problem.Message
		form.Focus = "vehicle"
		if !errors.Is(err, records.ErrNoVehiclePicked) {
			// The picked vehicle exists, so the picker keeps it.
			form.Vehicle, _ = strconv.ParseInt(picked, 10, 64)
			form.Focus = "service"
		}
		s.renderAllJobs(w, r, http.StatusUnprocessableEntity, form, 0)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.keepDate(w, form.Job.Date)
	http.Redirect(w, r, "/vehicles?saved="+strconv.FormatInt(number, 10), http.StatusSeeOther)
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

// pickedJob reads the job named in the address. On a vehicle's page the job
// must be on that vehicle. It answers 404 and returns false when there is
// no such job. back is the page the job was opened from, and path is the
// job's own address under it.
func (s *Server) pickedJob(w http.ResponseWriter, r *http.Request) (j records.VehicleJob, back, path string, ok bool) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return j, "", "", false
	}
	j, err = s.records.Job(r.Context(), number)
	if errors.Is(err, records.ErrNoJob) {
		http.NotFound(w, r)
		return j, "", "", false
	}
	if err != nil {
		s.fail(w, r, err)
		return j, "", "", false
	}
	if id := r.PathValue("id"); id != "" {
		if id != strconv.FormatInt(j.Vehicle.ID, 10) {
			http.NotFound(w, r)
			return j, "", "", false
		}
		return j, vehiclePath(j.Vehicle.ID), fmt.Sprintf("%s/%d", jobsPath(j.Vehicle.ID), number), true
	}
	return j, "/vehicles", fmt.Sprintf("/jobs/%d", number), true
}

// renderJobPage shows the page the job was opened from, with form above
// its jobs.
func (s *Server) renderJobPage(w http.ResponseWriter, r *http.Request, status int, j records.VehicleJob, form *jobForm) {
	if r.PathValue("id") != "" {
		s.renderVehicle(w, r, status, j.Vehicle, form, 0)
		return
	}
	form.Picker = true
	s.renderAllJobs(w, r, status, form, 0)
}

// editJobPage opens the job in the job form, with its saved amounts counted
// as typed, so that adding a service leaves them alone.
func (s *Server) editJobPage(w http.ResponseWriter, r *http.Request) {
	j, back, path, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	form := &jobForm{Action: path, Number: j.Number, Cancel: back, Job: j.Typed(), Vehicle: j.Vehicle.ID,
		SpentTyped: true, ChargedTyped: true, Focus: "service"}
	s.renderJobPage(w, r, http.StatusOK, j, form)
}

// editJob saves the edited job. On "All jobs" the picker can move it to
// another vehicle.
func (s *Server) editJob(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The app could not read this form.", http.StatusBadRequest)
		return
	}
	j, back, path, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	form := jobFormFrom(r, path)
	form.Number, form.Cancel, form.Vehicle = j.Number, back, j.Vehicle.ID
	var err error
	picked := r.PostFormValue("vehicle")
	if r.PathValue("id") != "" {
		err = s.records.EditJob(r.Context(), j.Number, j.Vehicle.ID, form.Job)
	} else {
		err = s.records.EditJobOnPicked(r.Context(), j.Number, picked, form.Job)
	}
	var problem *records.Problem
	switch {
	case errors.Is(err, records.ErrNoVehiclePicked):
		form.Message, form.Vehicle, form.Focus = records.ErrNoVehiclePicked.Message, 0, "vehicle"
		s.renderJobPage(w, r, http.StatusUnprocessableEntity, j, form)
		return
	case errors.As(err, &problem):
		form.Message, form.Focus = problem.Message, "service"
		if picked != "" {
			form.Vehicle, _ = strconv.ParseInt(picked, 10, 64)
		}
		s.renderJobPage(w, r, http.StatusUnprocessableEntity, j, form)
		return
	case errors.Is(err, records.ErrNoJob), errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, back+"?saved="+strconv.FormatInt(j.Number, 10), http.StatusSeeOther)
}

// deleteJobPage asks to confirm deleting the job, in place of the job form.
func (s *Server) deleteJobPage(w http.ResponseWriter, r *http.Request) {
	j, back, path, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	ask := fmt.Sprintf("Delete job %d from %s: %s?", j.Number, j.Date.Format("Jan 2, 2006"), j.Work())
	if r.PathValue("id") == "" {
		ask = fmt.Sprintf("Delete job %d from %s on the %s: %s?", j.Number, j.Date.Format("Jan 2, 2006"), j.Vehicle.Name(), j.Work())
	}
	form := &jobForm{Action: path + "/delete", Number: j.Number, Cancel: back, Ask: ask}
	s.renderJobPage(w, r, http.StatusOK, j, form)
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	j, back, _, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	err := s.records.DeleteJob(r.Context(), j.Number)
	if err != nil && !errors.Is(err, records.ErrNoJob) {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, back+"?deleted="+strconv.FormatInt(j.Number, 10), http.StatusSeeOther)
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
