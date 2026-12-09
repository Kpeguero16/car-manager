// Package web serves the app's pages. It is the only code that knows about
// HTTP.
package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"garage/internal/backups"
	"garage/internal/clock"
	"garage/internal/partsreceipts"
	"garage/internal/records"
	"garage/internal/signin"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// sessionCookie is the name of the cookie that holds the session token.
const sessionCookie = "garage_session"

// Tab is one of the five tabs in the top bar.
type Tab struct {
	Name string
	Path string
}

// Tabs are the app's five tabs, in the order the top bar shows them.
var Tabs = []Tab{
	{"Vehicles & jobs", "/vehicles"},
	{"Money", "/money"},
	{"Prices", "/prices"},
	{"Export", "/export"},
	{"Settings", "/settings"},
}

// Server serves the pages.
type Server struct {
	signin              *signin.SignIn
	records             *records.Records
	partsReceiptFiles   *partsreceipts.Folder
	partsReceiptChanges sync.RWMutex
	clock               clock.Clock
	backups             *backups.Backups
	pages               map[string]*template.Template
	mux                 *http.ServeMux

	// Version is the app's version, shown on the Settings tab.
	Version string
}

// New returns the server for the app. files is the parts receipts folder,
// and c
// gives "today" for the job form.
func New(s *signin.SignIn, r *records.Records, files *partsreceipts.Folder, c clock.Clock, copies *backups.Backups) (*Server, error) {
	srv := &Server{signin: s, records: r, partsReceiptFiles: files, clock: c, backups: copies, pages: map[string]*template.Template{}, mux: http.NewServeMux()}
	for _, name := range []string{"setup", "signin", "shell"} {
		t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		srv.pages[name] = t
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}

	srv.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	srv.mux.HandleFunc("GET /setup", srv.setupPage)
	srv.mux.HandleFunc("POST /setup", srv.setUp)
	srv.mux.HandleFunc("GET /signin", srv.signInPage)
	srv.mux.HandleFunc("POST /signin", srv.signIn)
	srv.mux.Handle("POST /signout", srv.signedIn(http.HandlerFunc(srv.signOut)))
	srv.mux.Handle("GET /{$}", srv.signedIn(http.RedirectHandler(Tabs[0].Path, http.StatusSeeOther)))
	if err := srv.addVehicles(); err != nil {
		return nil, err
	}
	srv.jobRoutes()
	if err := srv.addSettings(); err != nil {
		return nil, err
	}
	if err := srv.addPrices(); err != nil {
		return nil, err
	}
	if err := srv.addMoney(); err != nil {
		return nil, err
	}
	if err := srv.addExport(); err != nil {
		return nil, err
	}
	// The first tab, "Vehicles & jobs", Money, Prices, Export and Settings
	// have their own routes.
	for _, tab := range Tabs[1:] {
		if tab.Path == settingsPath {
			continue
		}
		if tab.Path == pricesPath {
			continue
		}
		if tab.Path == moneyPath {
			continue
		}
		if tab.Path == exportPath {
			continue
		}
		srv.mux.Handle("GET "+tab.Path, srv.signedIn(srv.tabPage(tab)))
	}
	srv.mux.Handle("/", srv.signedIn(http.NotFoundHandler()))
	return srv, nil
}

// ServeHTTP runs every request through the same checks, in this order:
// security headers, the Origin check on POST requests, the first-run setup,
// and then the page itself.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	// Every page loads its styles, scripts and images from the app itself,
	// and the browser refuses anything else. A blob: image is a photo he
	// picked, shown small on the job form before it is sent.
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	// Not "no-referrer": under that policy Chrome sends "Origin: null" on
	// the app's own forms, and the Origin check below refuses them.
	h.Set("Referrer-Policy", "same-origin")

	if r.Method == http.MethodPost && !sameOrigin(r) {
		http.Error(w, "The app refused this form because it was sent from another site.", http.StatusForbidden)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/static/") {
		// Pages can hold records, so a shared computer should not keep them.
		h.Set("Cache-Control", "no-store")
		needsSetup, err := s.signin.NeedsSetup(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if needsSetup && r.URL.Path != "/setup" {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		if !needsSetup && r.URL.Path == "/setup" {
			http.Redirect(w, r, "/signin", http.StatusSeeOther)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// sameOrigin reports whether the request's Origin header names the address
// the request was sent to. The app serves plain HTTP only, as
// docs/adr/0003 records. A request with no Origin header is refused.
func sameOrigin(r *http.Request) bool {
	return r.Header.Get("Origin") == "http://"+r.Host
}

// signedIn sends a browser with no valid session to the sign-in page.
func (s *Server) signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.signin.SignedIn(r.Context(), sessionToken(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !ok {
			http.Redirect(w, r, "/signin", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

type formPage struct {
	Message string
	Name    string
	// MinPasswordLength lets the browser check the length before sending.
	MinPasswordLength int
}

func (s *Server) setupPage(w http.ResponseWriter, r *http.Request) {
	// After a password reset, the name on printouts is still stored.
	name, err := s.signin.PrintoutName(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderSetup(w, r, http.StatusOK, formPage{Name: name})
}

// renderSetup shows the setup form. page carries the message and the name on
// printouts; the minimum password length is filled in here.
func (s *Server) renderSetup(w http.ResponseWriter, r *http.Request, status int, page formPage) {
	page.MinPasswordLength = signin.MinPasswordLength
	s.render(w, r, status, "setup", page)
}

func (s *Server) setUp(w http.ResponseWriter, r *http.Request) {
	name := r.PostFormValue("name")
	session, err := s.signin.SetUp(r.Context(), r.PostFormValue("password"), r.PostFormValue("confirm"), name)
	var problem *signin.Problem
	switch {
	case errors.As(err, &problem):
		s.renderSetup(w, r, http.StatusUnprocessableEntity, formPage{Message: problem.Message, Name: name})
		return
	case errors.Is(err, signin.ErrAlreadySetUp):
		http.Redirect(w, r, "/signin", http.StatusSeeOther)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r, session)
}

func (s *Server) signInPage(w http.ResponseWriter, r *http.Request) {
	if ok, err := s.signin.SignedIn(r.Context(), sessionToken(r)); err != nil {
		s.fail(w, r, err)
		return
	} else if ok {
		http.Redirect(w, r, Tabs[0].Path, http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "signin", formPage{})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	session, err := s.signin.SignIn(r.Context(), r.PostFormValue("password"))
	var problem *signin.Problem
	var wait *signin.WaitError
	switch {
	case errors.As(err, &wait):
		w.Header().Set("Retry-After", retryAfter(wait))
		s.render(w, r, http.StatusTooManyRequests, "signin", formPage{Message: wait.Error()})
		return
	case errors.As(err, &problem):
		s.render(w, r, http.StatusUnauthorized, "signin", formPage{Message: problem.Message})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r, session)
}

// startSession gives the browser its session cookie and opens the first tab.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, session signin.Session) {
	setSessionCookie(w, session.Token, int(signin.SessionLength/time.Second))
	http.Redirect(w, r, Tabs[0].Path, http.StatusSeeOther)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if err := s.signin.SignOut(r.Context(), sessionToken(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	setSessionCookie(w, "", -1)
	http.Redirect(w, r, "/signin", http.StatusSeeOther)
}

// setSessionCookie sets the session cookie to token for maxAge seconds. A
// negative maxAge deletes it.
func setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

type shellPage struct {
	Tab  Tab
	Tabs []Tab
	// DueCount is the number of vehicles due, which the first tab shows.
	// render fills it in.
	DueCount int
}

func (s *Server) tabPage(tab Tab) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, http.StatusOK, "shell", shellPage{Tab: tab, Tabs: Tabs})
	})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	data, err := s.withDueCount(r.Context(), data)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	if err := s.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// withDueCount returns a copy of data with the shell's DueCount filled in,
// when data is a shellPage or a page struct that embeds one, so every tab
// shows the count without its handler asking for it. Other pages, such as
// setup and sign-in, come back as they are.
func (s *Server) withDueCount(ctx context.Context, data any) (any, error) {
	v := reflect.ValueOf(data)
	if v.Kind() != reflect.Struct {
		return data, nil
	}
	// The copy is addressable, so the exported fields of its embedded
	// shellPage can be set.
	page := reflect.New(v.Type()).Elem()
	page.Set(v)
	count := page.FieldByName("DueCount")
	if !count.IsValid() {
		return data, nil
	}
	due, err := s.records.Due(ctx, s.clock.Now())
	if err != nil {
		return nil, err
	}
	count.SetInt(int64(len(due)))
	return page.Interface(), nil
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "Something went wrong. The app's log has the details.", http.StatusInternalServerError)
}

// changesPartsReceipts lets job and parts receipt edits run concurrently,
// but keeps them out while a download copies the database and files.
func (s *Server) changesPartsReceipts(handler http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.partsReceiptChanges.RLock()
		defer s.partsReceiptChanges.RUnlock()
		handler.ServeHTTP(w, r)
	})
}
