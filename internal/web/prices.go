package web

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"

	"garage/internal/records"
)

const pricesPath = "/prices"

// addPrices parses the Prices tab's page and adds its routes.
func (s *Server) addPrices() error {
	t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/shell.html", "templates/prices.html")
	if err != nil {
		return err
	}
	s.pages["prices"] = t
	s.mux.Handle("GET "+pricesPath, s.signedIn(http.HandlerFunc(s.pricesPage)))
	s.mux.Handle("POST "+pricesPath, s.signedIn(http.HandlerFunc(s.addService)))
	s.mux.Handle("POST "+pricesPath+"/{id}", s.signedIn(http.HandlerFunc(s.editService)))
	s.mux.Handle("POST "+pricesPath+"/{id}/remove", s.signedIn(http.HandlerFunc(s.removeService)))
	return nil
}

// priceRow is one service's row on the Prices tab. Its fields hold the saved
// name, amounts and reminder, or what he typed when the row was refused.
type priceRow struct {
	ID       int64
	Name     string
	Charges  string
	Parts    string
	Reminder string // blank for no reminder
	Profit   records.Cents
	// Refused is true when the fields hold what he typed. The saved profit
	// would not match them, so the row shows none.
	Refused bool
	// New is true for the row just saved, which the page highlights.
	New bool
}

type pricesPage struct {
	shellPage
	Rows []priceRow
	// NewRow is the new-service row at the bottom.
	NewRow priceRow
	// Saved is the message about the service just saved, made from
	// savedMessage with the service's name for %s.
	Saved        string
	savedMessage string
	// Message is the mistake on the row with MessageID, or on the
	// new-service row when MessageID is 0.
	Message   string
	MessageID int64
}

// What a saved row leads to: the ?key=id in the address and the message it
// shows, with the service's name for %s.
var priceMessages = []struct{ key, message string }{
	{"added", "Added %s."},
	{"back", "%s is back on the price list with its old amounts."},
	{"edited", "Saved %s."},
}

// renderPrices shows the Prices tab. typed is what he typed on the row the
// page's message is about. saved is the ID of a service just saved, or 0.
func (s *Server) renderPrices(w http.ResponseWriter, r *http.Request, status int, page pricesPage, typed records.TypedService, saved int64) {
	services, err := s.records.PriceList(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.shellPage = shellPage{Tabs: Tabs}
	for _, tab := range Tabs {
		if tab.Path == pricesPath {
			page.Tab = tab
		}
	}
	typedRow := func(row *priceRow) {
		row.Name, row.Charges, row.Parts, row.Reminder, row.Refused = typed.Name, typed.Charges, typed.Parts, typed.Reminder, true
	}
	for _, sv := range services {
		row := priceRow{ID: sv.ID, Name: sv.Name, Charges: sv.Charges.Plain(), Parts: sv.Parts.Plain(), Profit: sv.Charges - sv.Parts, New: sv.ID == saved}
		if sv.Reminder > 0 {
			row.Reminder = strconv.Itoa(sv.Reminder)
		}
		if page.Message != "" && page.MessageID == sv.ID {
			typedRow(&row)
		}
		// The saved service is gone if it was removed since.
		if row.New && page.savedMessage != "" {
			page.Saved = fmt.Sprintf(page.savedMessage, sv.Name)
		}
		page.Rows = append(page.Rows, row)
	}
	if page.Message != "" && page.MessageID == 0 {
		typedRow(&page.NewRow)
	}
	s.render(w, r, status, "prices", page)
}

func (s *Server) pricesPage(w http.ResponseWriter, r *http.Request) {
	var page pricesPage
	var saved int64
	for _, m := range priceMessages {
		if id, err := strconv.ParseInt(r.URL.Query().Get(m.key), 10, 64); err == nil {
			page.savedMessage, saved = m.message, id
			break
		}
	}
	s.renderPrices(w, r, http.StatusOK, page, records.TypedService{}, saved)
}

func typedService(r *http.Request) records.TypedService {
	return records.TypedService{
		Name:     r.PostFormValue("name"),
		Charges:  r.PostFormValue("charges"),
		Parts:    r.PostFormValue("parts"),
		Reminder: r.PostFormValue("reminder"),
	}
}

// savedPrices sends the browser to the Prices tab with the message for key
// about the service with the given ID.
func savedPrices(w http.ResponseWriter, r *http.Request, key string, id int64) {
	http.Redirect(w, r, fmt.Sprintf("%s?%s=%d", pricesPath, key, id), http.StatusSeeOther)
}

func (s *Server) addService(w http.ResponseWriter, r *http.Request) {
	typed := typedService(r)
	id, back, err := s.records.AddService(r.Context(), typed)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		s.renderPrices(w, r, http.StatusUnprocessableEntity, pricesPage{Message: problem.Message}, typed, 0)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if back {
		savedPrices(w, r, "back", id)
		return
	}
	savedPrices(w, r, "added", id)
}

// serviceID reads the service named in the address. It answers 404 and
// returns false when the address names none.
func serviceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

func (s *Server) editService(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	typed := typedService(r)
	err := s.records.EditService(r.Context(), id, typed)
	var problem *records.Problem
	switch {
	case errors.As(err, &problem):
		s.renderPrices(w, r, http.StatusUnprocessableEntity, pricesPage{Message: problem.Message, MessageID: id}, typed, 0)
		return
	case errors.Is(err, records.ErrNoService):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	savedPrices(w, r, "edited", id)
}

func (s *Server) removeService(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	err := s.records.RemoveService(r.Context(), id)
	switch {
	case errors.Is(err, records.ErrNoService):
		http.NotFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, pricesPath, http.StatusSeeOther)
}
