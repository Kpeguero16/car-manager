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
	s.mux.Handle("GET /vehicles", s.signedIn(http.HandlerFunc(s.vehiclesPage)))
	s.mux.Handle("GET /vehicles/new", s.signedIn(http.HandlerFunc(s.newVehiclePage)))
	s.mux.Handle("POST /vehicles", s.signedIn(http.HandlerFunc(s.addVehicle)))
	s.mux.Handle("GET /vehicles/{id}", s.signedIn(http.HandlerFunc(s.vehiclePage)))
	s.mux.Handle("GET /vehicles/{id}/edit", s.signedIn(http.HandlerFunc(s.editVehiclePage)))
	s.mux.Handle("POST /vehicles/{id}", s.signedIn(http.HandlerFunc(s.editVehicle)))
	s.mux.Handle("POST /vehicles/{id}/jobs", s.signedIn(http.HandlerFunc(s.addJob)))
}

type vehiclesPage struct {
	shellPage
	Customers []records.Customer
	// Picked is the vehicle open on the right. Its ID is 0 when none is.
	Picked records.Vehicle
	// Form is the form to add or edit a vehicle, when one is open.
	Form *vehicleForm

	// The rest is for the picked vehicle when no vehicle form is open: its
	// jobs, the job form and the price list the form picks from.
	Jobs      records.JobList
	JobForm   *jobForm
	PriceList []records.Service
	// Saved is the message about a job just saved, and SavedNumber is its
	// number, or 0.
	Saved       string
	SavedNumber int64
}

type vehicleForm struct {
	Title   string
	Action  string
	Cancel  string
	Message string
	Vehicle records.Vehicle
}

// renderVehicles shows the tab with the vehicle list filled in.
func (s *Server) renderVehicles(w http.ResponseWriter, r *http.Request, status int, page vehiclesPage) {
	customers, err := s.records.Customers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.shellPage = shellPage{Tab: Tabs[0], Tabs: Tabs}
	page.Customers = customers
	s.render(w, r, status, "vehicles", page)
}

func (s *Server) vehiclesPage(w http.ResponseWriter, r *http.Request) {
	s.renderVehicles(w, r, http.StatusOK, vehiclesPage{})
}

// vehiclePath is the address of a vehicle's page.
func vehiclePath(id int64) string { return fmt.Sprintf("/vehicles/%d", id) }

func newVehicleForm() *vehicleForm {
	return &vehicleForm{Title: "New vehicle", Action: "/vehicles", Cancel: "/vehicles"}
}

func (s *Server) newVehiclePage(w http.ResponseWriter, r *http.Request) {
	s.renderVehicles(w, r, http.StatusOK, vehiclesPage{Form: newVehicleForm()})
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
		form := newVehicleForm()
		form.Message, form.Vehicle = problem.Message, v
		s.renderVehicles(w, r, http.StatusUnprocessableEntity, vehiclesPage{Form: form})
		return
	case err != nil:
		s.fail(w, r, err)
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
