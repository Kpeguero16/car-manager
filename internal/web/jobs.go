package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	// SpentTyped and ChargedTyped are true once the mechanic has typed in
	// that amount, so the browser stops filling it in from the services.
	SpentTyped   bool
	ChargedTyped bool
}

// jobFormFrom reads the job form as the mechanic sent it. The request's
// form must already be parsed.
func jobFormFrom(r *http.Request, v records.Vehicle) *jobForm {
	return &jobForm{
		Action: jobsPath(v.ID),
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
// the address carries the date he set, which the form keeps, and the saved
// job's number, which the page highlights.
func (s *Server) vehiclePage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	form := &jobForm{Action: jobsPath(v.ID)}
	form.Job.Date = s.clock.Now().Format(records.DateLayout)
	q := r.URL.Query()
	if _, err := time.Parse(records.DateLayout, q.Get("date")); err == nil {
		form.Job.Date = q.Get("date")
	}
	saved, _ := strconv.ParseInt(q.Get("saved"), 10, 64)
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
	form := jobFormFrom(r, v)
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
	q := url.Values{"date": {strings.TrimSpace(form.Job.Date)}, "saved": {strconv.FormatInt(number, 10)}}
	http.Redirect(w, r, vehiclePath(v.ID)+"?"+q.Encode(), http.StatusSeeOther)
}
