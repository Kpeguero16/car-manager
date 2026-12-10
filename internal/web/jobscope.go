package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"garage/internal/records"
)

// jobScope is the page a job form and its job rows are on: one vehicle's
// page, or "All jobs", which is for every vehicle. Only its methods and the
// two functions that build it tell the two apart.
type jobScope struct {
	// vehicle is the vehicle whose page it is. Its ID is 0 on "All jobs".
	vehicle records.Vehicle
}

// jobScope reads the scope of a page or a new job from the address. It
// answers 404 and returns false when the address names a vehicle that does
// not exist.
func (s *Server) jobScope(w http.ResponseWriter, r *http.Request) (jobScope, bool) {
	if r.PathValue("id") == "" {
		return jobScope{}, true
	}
	v, ok := s.pickedVehicle(w, r)
	return jobScope{vehicle: v}, ok
}

// jobScopeOf reads the scope of an address that names job j. It returns
// false when the address names a vehicle the job is not on.
func jobScopeOf(r *http.Request, j records.VehicleJob) (jobScope, bool) {
	id := r.PathValue("id")
	if id == "" {
		return jobScope{}, true
	}
	return jobScope{vehicle: j.Vehicle}, id == strconv.FormatInt(j.Vehicle.ID, 10)
}

// everyVehicle is true on "All jobs".
func (sc jobScope) everyVehicle() bool { return sc.vehicle.ID == 0 }

// back is the address of the scope's page.
func (sc jobScope) back() string {
	if sc.everyVehicle() {
		return "/vehicles"
	}
	return vehiclePath(sc.vehicle.ID)
}

// action is the address the form for a new job posts to.
func (sc jobScope) action() string {
	if sc.everyVehicle() {
		return "/jobs"
	}
	return vehiclePath(sc.vehicle.ID) + "/jobs"
}

// jobPath is the address of the job with the given number, as opened from
// the scope's page.
func (sc jobScope) jobPath(number int64) string {
	return fmt.Sprintf("%s/%d", sc.action(), number)
}

// picker is true when the scope's job form has a vehicle picker.
func (sc jobScope) picker() bool { return sc.everyVehicle() }

// onVehicle names the vehicle a job is on, for a message about the job. A
// vehicle's page has already named it, so there it is "".
func (sc jobScope) onVehicle(v records.Vehicle) string {
	if sc.everyVehicle() {
		return " on the " + v.Name()
	}
	return ""
}

// newForm is the empty job form the scope's page opens with. q is the
// address's query. On "All jobs" the picker starts on no vehicle after a
// save, ready for the next one, and on a vehicle just added from the picker,
// whose ID the address carries.
func (sc jobScope) newForm(q url.Values) *jobForm {
	form := &jobForm{Action: sc.action()}
	if !sc.everyVehicle() {
		return form
	}
	if saved, _ := strconv.ParseInt(q.Get("saved"), 10, 64); saved != 0 {
		form.Focus = "vehicle"
	}
	if form.Vehicle, _ = strconv.ParseInt(q.Get("vehicle"), 10, 64); form.Vehicle != 0 {
		form.Focus = "service"
	}
	return form
}

// sentForm reads the job form as the mechanic sent it to action, with the
// vehicle the job goes on: the scope's own, or on "All jobs" the picked one.
// It returns records.ErrNoVehicle when the picker was sent with no vehicle.
// The request's form must already be parsed.
func (sc jobScope) sentForm(r *http.Request, action string) (*jobForm, error) {
	form := jobFormFrom(r, action)
	form.Focus = "service"
	if !sc.everyVehicle() {
		form.Vehicle = sc.vehicle.ID
		return form, nil
	}
	id, err := strconv.ParseInt(r.PostFormValue("vehicle"), 10, 64)
	if err != nil {
		return form, records.ErrNoVehicle
	}
	form.Vehicle = id
	return form, nil
}

// noVehiclePicked is the message when the picker names no vehicle, or one
// that does not exist.
const noVehiclePicked = "Pick the vehicle the job was on."

// refuse puts on form why the job was not saved, and returns true, when err
// is a mistake the mechanic can fix on the form. On "All jobs" that includes
// a vehicle that does not exist, and the picker keeps the picked vehicle
// only when it takes jobs.
func (sc jobScope) refuse(form *jobForm, err error) bool {
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		form.Message = problem.Message
	case sc.everyVehicle() && errors.Is(err, records.ErrNoVehicle):
		form.Message = noVehiclePicked
	default:
		return false
	}
	if sc.everyVehicle() && (errors.Is(err, records.ErrNoVehicle) || errors.Is(err, records.ErrArchivedVehicle)) {
		// The picker has no such vehicle, so it starts empty.
		form.Vehicle, form.Focus = 0, "vehicle"
	}
	return true
}

// entry is form as the scope's page shows it. An archived vehicle's page
// shows the archived notice in its place, with the form's message.
func (sc jobScope) entry(form *jobForm) jobEntry {
	if sc.vehicle.Archived {
		return sc.notice(form.Message)
	}
	return formEntry(form)
}

// notice is the archived notice on the scope's page. message is why
// something he sent was refused, or "". The notice has a Cancel that leads
// back to the scope's page, except on the archived vehicle's own page, which
// has nothing to go back to.
func (sc jobScope) notice(message string) jobEntry {
	n := &archivedNotice{Message: message}
	if !sc.vehicle.Archived {
		n.Cancel = sc.back()
	}
	return noticeEntry(n)
}

// page loads the scope's page, with its jobs under entry, and returns the
// name of its template and its page struct. saved is the number of a job
// just saved, or 0, and the page says so when it lists it.
func (sc jobScope) page(ctx context.Context, recs *records.Records, list vehicleList, entry jobEntry, saved int64) (string, any, error) {
	if sc.everyVehicle() {
		all, err := recs.AllJobs(ctx)
		if err != nil {
			return "", nil, err
		}
		page := allJobsPage{shellPage: list.shell(), vehicleList: list, Jobs: all, Entry: entry, scope: sc}
		for _, m := range all.Months {
			for _, j := range m.Jobs {
				if j.Number == saved {
					page.SavedNumber = saved
					sc.say(entry.Form, j)
				}
			}
		}
		return "alljobs", page, nil
	}
	jobs, err := recs.JobsOf(ctx, sc.vehicle.ID)
	if err != nil {
		return "", nil, err
	}
	page := vehicleJobsPage{shellPage: list.shell(), vehicleList: list, Vehicle: sc.vehicle, Jobs: jobs, Entry: entry, scope: sc}
	for _, j := range jobs.Jobs {
		if j.Number == saved {
			page.SavedNumber = saved
			sc.say(entry.Form, records.VehicleJob{Job: j, Vehicle: sc.vehicle})
		}
	}
	if form := entry.Form; form != nil {
		form.Odometer = jobs.Odometer
		if form.Saved != "" || form.Message != "" {
			form.Focus = "service"
		}
	}
	return "vehiclejobs", page, nil
}

// say puts on form that job j was just saved. form is nil when the page
// shows something else in the form's place, which says nothing.
func (sc jobScope) say(form *jobForm, j records.VehicleJob) {
	if form != nil {
		form.Saved = fmt.Sprintf("Saved job %d%s: %s.", j.Number, sc.onVehicle(j.Vehicle), j.Work())
	}
}
