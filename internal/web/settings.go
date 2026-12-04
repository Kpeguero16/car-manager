package web

import (
	"errors"
	"html/template"
	"net/http"

	"garage/internal/signin"
)

const settingsPath = "/settings"

// What a saved form on the Settings tab leads to: the ?saved= value and the
// message it shows.
var savedMessages = map[string]string{
	"name":     "Saved the name on printouts.",
	"password": "Changed the password. Every other browser is signed out.",
}

// addSettings parses the Settings tab's page and adds its routes.
func (s *Server) addSettings() error {
	t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/shell.html", "templates/settings.html")
	if err != nil {
		return err
	}
	s.pages["settings"] = t
	s.mux.Handle("GET "+settingsPath, s.signedIn(http.HandlerFunc(s.settingsPage)))
	s.mux.Handle("POST "+settingsPath+"/name", s.signedIn(http.HandlerFunc(s.saveName)))
	s.mux.Handle("POST "+settingsPath+"/password", s.signedIn(http.HandlerFunc(s.changePassword)))
	return nil
}

type settingsPage struct {
	shellPage
	Name    string
	Saved   string
	Version string
	// NameMessage and PasswordMessage are mistakes on the two forms.
	NameMessage     string
	PasswordMessage string
	// MinPasswordLength lets the browser check the length before sending.
	MinPasswordLength int
}

// renderSettings shows the Settings tab. page carries what the form sent
// back, if anything; the rest is filled in here.
func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, status int, page settingsPage) {
	page.shellPage = shellPage{Tabs: Tabs}
	for _, tab := range Tabs {
		if tab.Path == settingsPath {
			page.Tab = tab
		}
	}
	if page.NameMessage == "" {
		name, err := s.signin.PrintoutName(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		page.Name = name
	}
	page.Version = s.Version
	page.MinPasswordLength = signin.MinPasswordLength
	s.render(w, r, status, "settings", page)
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	s.renderSettings(w, r, http.StatusOK, settingsPage{Saved: savedMessages[r.URL.Query().Get("saved")]})
}

func (s *Server) saveName(w http.ResponseWriter, r *http.Request) {
	name := r.PostFormValue("name")
	err := s.signin.SetPrintoutName(r.Context(), name)
	var problem *signin.Problem
	switch {
	case errors.As(err, &problem):
		s.renderSettings(w, r, http.StatusUnprocessableEntity, settingsPage{Name: name, NameMessage: problem.Message})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, settingsPath+"?saved=name", http.StatusSeeOther)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	err := s.signin.ChangePassword(r.Context(), sessionToken(r), r.PostFormValue("current"), r.PostFormValue("password"), r.PostFormValue("confirm"))
	var problem *signin.Problem
	var wait *signin.WaitError
	switch {
	case errors.As(err, &wait):
		w.Header().Set("Retry-After", retryAfter(wait))
		s.renderSettings(w, r, http.StatusTooManyRequests, settingsPage{PasswordMessage: wait.Error()})
		return
	case errors.As(err, &problem):
		s.renderSettings(w, r, http.StatusUnprocessableEntity, settingsPage{PasswordMessage: problem.Message})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, settingsPath+"?saved=password", http.StatusSeeOther)
}
