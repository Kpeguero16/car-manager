package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"garage/internal/records"
)

// vehicleRoutes serves the "Vehicles & jobs" tab: the vehicle list on the
// left, and on the right the picked vehicle or the form to add or edit one.
func (s *Server) vehicleRoutes() {
	s.mux.Handle("GET /vehicles", s.signedIn(http.HandlerFunc(s.allJobsPage)))
	s.mux.Handle("GET /vehicles/new", s.signedIn(http.HandlerFunc(s.newVehiclePage)))
	s.mux.Handle("POST /vehicles", s.signedIn(http.HandlerFunc(s.addVehicle)))
	s.mux.Handle("GET /vehicles/{id}", s.signedIn(http.HandlerFunc(s.vehiclePage)))
	s.mux.Handle("GET /vehicles/{id}/edit", s.signedIn(http.HandlerFunc(s.editVehiclePage)))
	s.mux.Handle("POST /vehicles/{id}", s.signedIn(http.HandlerFunc(s.editVehicle)))
	s.mux.Handle("POST /vehicles/{id}/archive", s.signedIn(http.HandlerFunc(s.archiveVehicle)))
	s.mux.Handle("POST /vehicles/{id}/bring-back", s.signedIn(http.HandlerFunc(s.bringBackVehicle)))
	s.mux.Handle("GET /vehicles/{id}/delete", s.signedIn(http.HandlerFunc(s.deleteVehiclePage)))
	s.mux.Handle("POST /vehicles/{id}/delete", s.signedIn(http.HandlerFunc(s.deleteVehicle)))
	s.mux.Handle("POST /vehicles/{id}/jobs", s.signedIn(http.HandlerFunc(s.addJob)))
	s.mux.Handle("POST /jobs", s.signedIn(http.HandlerFunc(s.addJobOnAllJobs)))
}

type vehiclesPage struct {
	shellPage
	// Customers are every vehicle by customer, archived ones included.
	// Pickable leaves archived vehicles out, for the vehicle picker.
	Customers []records.Customer
	Pickable  []records.Customer
	// AnyArchived is true when some vehicle is archived, so the list offers
	// the "show archived" switch. ShowArchived turns the switch on, which
	// happens when the picked vehicle is archived.
	AnyArchived  bool
	ShowArchived bool
	// Picked is the vehicle open on the right. Its ID is 0 when none is.
	Picked records.Vehicle
	// Form is the form to add or edit a vehicle, when one is open.
	Form *vehicleForm
	// Delete asks whether to delete the picked vehicle, when it is open.
	Delete *deleteForm

	// The rest is for the picked vehicle when no vehicle form is open: its
	// jobs, the job form and the price list the form picks from.
	Jobs      records.JobList
	JobForm   *jobForm
	PriceList []records.Service
	// Saved is the message about a job just saved, and SavedNumber is its
	// number, or 0.
	Saved       string
	SavedNumber int64

	// AllOpen is true on "All jobs", which lists AllJobs under the job
	// form. JobCount is the number of jobs on every vehicle.
	AllOpen  bool
	AllJobs  records.EveryJob
	JobCount int
}

type vehicleForm struct {
	Title   string
	Action  string
	Cancel  string
	Message string
	Vehicle records.Vehicle
	// ForAllJobs is true when he opened the form from the vehicle picker
	// on "All jobs". Saving then goes back there with the new vehicle
	// picked.
	ForAllJobs bool
}

// renderVehicles shows the tab with the vehicle list filled in.
func (s *Server) renderVehicles(w http.ResponseWriter, r *http.Request, status int, page vehiclesPage) {
	customers, err := s.records.Customers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	count, err := s.records.CountJobs(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.shellPage = shellPage{Tab: Tabs[0], Tabs: Tabs}
	page.Customers = customers
	for _, c := range customers {
		pickable := records.Customer{Name: c.Name}
		for _, v := range c.Vehicles {
			if v.Archived {
				page.AnyArchived = true
			} else {
				pickable.Vehicles = append(pickable.Vehicles, v)
			}
		}
		if pickable.Vehicles != nil {
			page.Pickable = append(page.Pickable, pickable)
		}
	}
	page.ShowArchived = page.Picked.Archived
	page.JobCount = count
	s.render(w, r, status, "vehicles", page)
}

// vehiclePath is the address of a vehicle's page.
func vehiclePath(id int64) string { return fmt.Sprintf("/vehicles/%d", id) }

// forAllJobs is the value of the "for" field that marks a new vehicle
// form opened from the picker on "All jobs".
const forAllJobs = "all-jobs"

func newVehicleForm(forAll bool) *vehicleForm {
	return &vehicleForm{Title: "New vehicle", Action: "/vehicles", Cancel: "/vehicles", ForAllJobs: forAll}
}

func (s *Server) newVehiclePage(w http.ResponseWriter, r *http.Request) {
	s.renderVehicles(w, r, http.StatusOK, vehiclesPage{Form: newVehicleForm(r.URL.Query().Get("for") == forAllJobs)})
}

// vehicleFromForm reads the vehicle form's fields as typed.
func vehicleFromForm(r *http.Request) records.Vehicle {
	return records.Vehicle{
		Year:     r.PostFormValue("year"),
		Make:     r.PostFormValue("make"),
		Model:    r.PostFormValue("model"),
		Customer: r.PostFormValue("customer"),
		Plate:    r.PostFormValue("plate"),
		VIN:      r.PostFormValue("vin"),
	}
}

func (s *Server) addVehicle(w http.ResponseWriter, r *http.Request) {
	v := vehicleFromForm(r)
	id, err := s.records.AddVehicle(r.Context(), v)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		form := newVehicleForm(r.PostFormValue("for") == forAllJobs)
		form.Message, form.Vehicle = problem.Message, v
		s.renderVehicles(w, r, http.StatusUnprocessableEntity, vehiclesPage{Form: form})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if r.PostFormValue("for") == forAllJobs {
		http.Redirect(w, r, fmt.Sprintf("/vehicles?vehicle=%d", id), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, vehiclePath(id), http.StatusSeeOther)
}

// pickedVehicle reads the vehicle named in the address. It answers 404 and
// returns false when there is no such vehicle.
func (s *Server) pickedVehicle(w http.ResponseWriter, r *http.Request) (records.Vehicle, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return records.Vehicle{}, false
	}
	v, err := s.records.Vehicle(r.Context(), id)
	if errors.Is(err, records.ErrNoVehicle) {
		http.NotFound(w, r)
		return records.Vehicle{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return records.Vehicle{}, false
	}
	return v, true
}

func editVehicleForm(v records.Vehicle) *vehicleForm {
	return &vehicleForm{
		Title:   "Edit vehicle",
		Action:  vehiclePath(v.ID),
		Cancel:  vehiclePath(v.ID),
		Vehicle: v,
	}
}

func (s *Server) editVehiclePage(w http.ResponseWriter, r *http.Request) {
	if v, ok := s.pickedVehicle(w, r); ok {
		s.renderVehicles(w, r, http.StatusOK, vehiclesPage{Picked: v, Form: editVehicleForm(v)})
	}
}

func (s *Server) editVehicle(w http.ResponseWriter, r *http.Request) {
	saved, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	v := vehicleFromForm(r)
	v.ID = saved.ID
	err := s.records.EditVehicle(r.Context(), v)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		form := editVehicleForm(v)
		form.Message = problem.Message
		s.renderVehicles(w, r, http.StatusUnprocessableEntity, vehiclesPage{Picked: saved, Form: form})
		return
	case errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, vehiclePath(v.ID), http.StatusSeeOther)
}

func (s *Server) archiveVehicle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	if err := s.records.ArchiveVehicle(r.Context(), v.ID); errors.Is(err, records.ErrNoVehicle) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	// He no longer expects to see it, so he goes back to "All jobs".
	http.Redirect(w, r, "/vehicles", http.StatusSeeOther)
}

func (s *Server) bringBackVehicle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	if err := s.records.BringBackVehicle(r.Context(), v.ID); errors.Is(err, records.ErrNoVehicle) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, vehiclePath(v.ID), http.StatusSeeOther)
}

// deleteForm asks whether to delete the picked vehicle. Message says why the
// vehicle can't be deleted, when it can't.
type deleteForm struct {
	Message string
}

// deleteVehiclePage asks before deleting the vehicle, since a delete can't be
// undone.
func (s *Server) deleteVehiclePage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	form := &deleteForm{}
	if v.HasJobs {
		form.Message = records.ErrVehicleHasJobs.Message
	}
	s.renderVehicles(w, r, http.StatusOK, vehiclesPage{Picked: v, Delete: form})
}

func (s *Server) deleteVehicle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	err := s.records.DeleteVehicle(r.Context(), v.ID)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		v.HasJobs = true
		s.renderVehicles(w, r, http.StatusUnprocessableEntity, vehiclesPage{Picked: v, Delete: &deleteForm{Message: problem.Message}})
		return
	case errors.Is(err, records.ErrNoVehicle):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/vehicles", http.StatusSeeOther)
}
