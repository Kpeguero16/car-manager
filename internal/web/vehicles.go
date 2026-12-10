package web

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"

	"garage/internal/records"
)

// vehicleScreens are the five screens of the "Vehicles & jobs" tab. Each has
// its own page struct and its own template file, which fills the pane beside
// the vehicle list. The two job screens share the blocks in jobform.html, and
// the customer receipt takes its print button from print.html.
var vehicleScreens = map[string][]string{
	"vehicleform":     nil,
	"vehicledelete":   nil,
	"vehiclejobs":     {"jobform"},
	"alljobs":         {"jobform"},
	"customerreceipt": {"print"},
}

// addVehicles parses the screens of the "Vehicles & jobs" tab and adds its
// routes: the vehicle list on the left, and on the right the picked vehicle
// or the form to add or edit one.
func (s *Server) addVehicles() error {
	for name, shared := range vehicleScreens {
		files := []string{"templates/layout.html", "templates/shell.html", "templates/vehiclelist.html"}
		for _, f := range append(shared, name) {
			files = append(files, "templates/"+f+".html")
		}
		t, err := template.ParseFS(templateFiles, files...)
		if err != nil {
			return err
		}
		s.pages[name] = t
	}
	s.mux.Handle("GET /vehicles", s.signedIn(http.HandlerFunc(s.jobsPage)))
	s.mux.Handle("GET /vehicles/new", s.signedIn(http.HandlerFunc(s.newVehiclePage)))
	s.mux.Handle("POST /vehicles", s.signedIn(http.HandlerFunc(s.addVehicle)))
	s.mux.Handle("GET /vehicles/{id}", s.signedIn(http.HandlerFunc(s.jobsPage)))
	s.mux.Handle("GET /vehicles/{id}/edit", s.signedIn(http.HandlerFunc(s.editVehiclePage)))
	s.mux.Handle("POST /vehicles/{id}", s.signedIn(http.HandlerFunc(s.editVehicle)))
	s.mux.Handle("POST /vehicles/{id}/archive", s.signedIn(http.HandlerFunc(s.archiveVehicle)))
	s.mux.Handle("POST /vehicles/{id}/bring-back", s.signedIn(http.HandlerFunc(s.bringBackVehicle)))
	s.mux.Handle("GET /vehicles/{id}/delete", s.signedIn(http.HandlerFunc(s.deleteVehiclePage)))
	s.mux.Handle("POST /vehicles/{id}/delete", s.signedIn(http.HandlerFunc(s.deleteVehicle)))
	s.mux.Handle("POST /vehicles/{id}/jobs", s.signedIn(s.changesPartsReceipts(s.addJob)))
	s.mux.Handle("POST /jobs", s.signedIn(s.changesPartsReceipts(s.addJob)))
	return nil
}

// vehicleList is the vehicle list on the left of every screen of the tab.
type vehicleList struct {
	// Customers are every vehicle by customer, archived ones included.
	Customers []records.Customer
	// JobCount is the number of jobs on every vehicle.
	JobCount int
	// AnyArchived is true when some vehicle is archived, so the list offers
	// the "show archived" switch. ShowArchived turns the switch on, which
	// happens when the picked vehicle is archived.
	AnyArchived  bool
	ShowArchived bool
	// AllOn is true when the "All jobs" row is on. Otherwise On is the ID
	// of the vehicle whose row is on, or 0 when no row is.
	AllOn bool
	On    int64
	// Due is what each vehicle is due for, by vehicle ID.
	Due map[int64][]records.Due
}

// shell is the top bar around every screen of the tab. Its count of vehicles
// due comes from the list, so the page reads what is due once.
func (l vehicleList) shell() shellPage { return newShell(Tabs[0].Path, len(l.Due)) }

// vehicleList loads the vehicle list with picked's row on, or with the "All
// jobs" row on when allJobs is true. A picked vehicle with ID 0 turns no
// vehicle's row on. It answers with an error page and returns false when
// the list can't be read.
func (s *Server) vehicleList(w http.ResponseWriter, r *http.Request, picked records.Vehicle, allJobs bool) (vehicleList, bool) {
	customers, err := s.records.Customers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return vehicleList{}, false
	}
	count, err := s.records.CountJobs(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return vehicleList{}, false
	}
	due, err := s.records.Due(r.Context(), s.clock.Now())
	if err != nil {
		s.fail(w, r, err)
		return vehicleList{}, false
	}
	list := vehicleList{Customers: customers, JobCount: count, ShowArchived: picked.Archived, AllOn: allJobs, On: picked.ID, Due: due}
	for _, c := range customers {
		for _, v := range c.Vehicles {
			list.AnyArchived = list.AnyArchived || v.Archived
		}
	}
	return list, true
}

// vehicleFormPage is the screen with the form to add or edit a vehicle.
type vehicleFormPage struct {
	shellPage
	vehicleList
	Form *vehicleForm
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
	// Customers are the names the customer field suggests: every customer
	// so far.
	Customers []string
}

// renderVehicleForm shows form beside the vehicle list. picked is the
// vehicle being edited, or the zero vehicle for a new one.
func (s *Server) renderVehicleForm(w http.ResponseWriter, r *http.Request, status int, picked records.Vehicle, form *vehicleForm) {
	list, ok := s.vehicleList(w, r, picked, false)
	if !ok {
		return
	}
	for _, c := range list.Customers {
		form.Customers = append(form.Customers, c.Name)
	}
	s.render(w, r, status, "vehicleform", vehicleFormPage{shellPage: list.shell(), vehicleList: list, Form: form})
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
	s.renderVehicleForm(w, r, http.StatusOK, records.Vehicle{}, newVehicleForm(r.URL.Query().Get("for") == forAllJobs))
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
		s.renderVehicleForm(w, r, http.StatusUnprocessableEntity, records.Vehicle{}, form)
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
		s.renderVehicleForm(w, r, http.StatusOK, v, editVehicleForm(v))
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
		s.renderVehicleForm(w, r, http.StatusUnprocessableEntity, saved, form)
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

// vehicleDeletePage is the screen that asks whether to delete Vehicle.
// Message says why the vehicle can't be deleted, when it can't.
type vehicleDeletePage struct {
	shellPage
	vehicleList
	Vehicle records.Vehicle
	Message string
}

// renderVehicleDelete shows the question about v beside the vehicle list.
func (s *Server) renderVehicleDelete(w http.ResponseWriter, r *http.Request, status int, v records.Vehicle, message string) {
	list, ok := s.vehicleList(w, r, v, false)
	if !ok {
		return
	}
	s.render(w, r, status, "vehicledelete", vehicleDeletePage{shellPage: list.shell(), vehicleList: list, Vehicle: v, Message: message})
}

// deleteVehiclePage asks before deleting the vehicle, since a delete can't be
// undone.
func (s *Server) deleteVehiclePage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.pickedVehicle(w, r)
	if !ok {
		return
	}
	var message string
	if v.HasJobs {
		message = records.ErrVehicleHasJobs.Message
	}
	s.renderVehicleDelete(w, r, http.StatusOK, v, message)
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
		s.renderVehicleDelete(w, r, http.StatusUnprocessableEntity, v, problem.Message)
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
