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
	services, err := s.records.Services(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page := vehiclesPage{Picked: v, Jobs: jobs, JobForm: form, PriceList: services}
	for _, j := range jobs.Jobs {
		if j.Number == saved {
			page.SavedNumber = j.Number
			page.Saved = fmt.Sprintf("Saved job %d: %s.", j.Number, j.Work())
		}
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
	services, err := s.records.Services(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page := vehiclesPage{AllOpen: true, AllJobs: all, JobForm: form, PriceList: services}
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
		if !errors.Is(err, records.ErrNoVehiclePicked) && !errors.Is(err, records.ErrArchivedVehicle) {
			// The picked vehicle takes jobs, so the picker keeps it.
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
