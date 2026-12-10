// Package apptest starts the whole app for tests at the HTTP seam: a real
// SQLite file in an empty temporary folder, a real HTTP server and a clock the
// test sets.
package apptest

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"garage/internal/app"
	"garage/internal/clock"
)

// Start is the date the test clock starts on.
var Start = time.Date(2026, time.November, 21, 9, 0, 0, 0, time.UTC)

// Version is the version the app under test reports.
const Version = "1.2.3-test"

// App is a running app.
type App struct {
	URL     string
	Clock   *clock.Manual
	DataDir string

	t      testing.TB
	server *httptest.Server
	app    *app.App
}

// New starts the app against an empty temporary folder.
func New(t testing.TB) *App {
	t.Helper()
	return StartIn(t, t.TempDir(), clock.NewManual(Start))
}

// StartIn starts the app against dataDir, which may hold an earlier run's
// data. It stops when the test ends.
func StartIn(t testing.TB, dataDir string, c *clock.Manual) *App {
	t.Helper()
	a, err := app.New(app.Config{DataDir: dataDir, Clock: c, Version: Version})
	if err != nil {
		t.Fatalf("start the app: %v", err)
	}
	srv := httptest.NewServer(a.Handler())
	ta := &App{URL: srv.URL, Clock: c, DataDir: dataDir, t: t, server: srv, app: a}
	t.Cleanup(ta.Stop)
	return ta
}

// Stop shuts the server down and closes the database. It is safe to call
// more than once.
func (a *App) Stop() {
	if a.server == nil {
		return
	}
	a.server.Close()
	if err := a.app.Close(); err != nil {
		a.t.Errorf("close the app: %v", err)
	}
	a.server = nil
}

// Browser is one browser: it keeps its own cookies and follows redirects.
type Browser struct {
	app    *App
	client *http.Client
}

// Browser returns a new browser with no cookies.
func (a *App) Browser() *Browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		a.t.Fatal(err)
	}
	return &Browser{app: a, client: &http.Client{Jar: jar}}
}

// Page is what the browser ended up on after following redirects.
type Page struct {
	Status int
	// Path is the address of the final page, without the host.
	Path   string
	Body   string
	Header http.Header
	// Cookies are the raw Set-Cookie headers of every response on the way.
	Cookies []string
}

// Get opens path and fails the test if a redirect sends the browser to
// another page. A test that checks where a redirect goes uses Follow.
func (b *Browser) Get(path string) Page {
	b.app.t.Helper()
	p := b.Follow(path)
	want, err := url.Parse(path)
	if err != nil {
		b.app.t.Fatal(err)
	}
	if p.Path != want.Path {
		b.app.t.Fatalf("GET %s ended on %s", path, p.Path)
	}
	return p
}

// Follow opens path, follows any redirect and returns the page it ends on.
// The test checks the page's Path itself.
func (b *Browser) Follow(path string) Page {
	b.app.t.Helper()
	req, err := http.NewRequest(http.MethodGet, b.app.URL+path, nil)
	if err != nil {
		b.app.t.Fatal(err)
	}
	return b.do(req)
}

// Post submits a form to path, as a browser on the app's own pages does.
func (b *Browser) Post(path string, form url.Values) Page {
	b.app.t.Helper()
	return b.PostFrom(b.app.URL, path, form)
}

// PostFrom submits a form to path with the given Origin header. An empty
// origin sends none.
func (b *Browser) PostFrom(origin, path string, form url.Values) Page {
	b.app.t.Helper()
	req, err := b.formRequest(origin, path, form)
	if err != nil {
		b.app.t.Fatal(err)
	}
	return b.do(req)
}

// PostFromGoroutine submits a form to path as Post does, from a goroutine
// the test started. Only the test's own goroutine may stop the test, so it
// returns an error where Post would stop it.
func (b *Browser) PostFromGoroutine(path string, form url.Values) (Page, error) {
	req, err := b.formRequest(b.app.URL, path, form)
	if err != nil {
		return Page{}, err
	}
	return b.send(req)
}

func (b *Browser) formRequest(origin, path string, form url.Values) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodPost, b.app.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req, nil
}

// File is a file the browser attaches to a form, with the name the
// mechanic's computer gives it.
type File struct {
	Name    string
	Content []byte
}

// PostFiles submits a form with files attached to the field named field, as
// a browser sends a form with a file field.
func (b *Browser) PostFiles(path string, form url.Values, field string, files ...File) Page {
	b.app.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, values := range form {
		for _, v := range values {
			if err := w.WriteField(name, v); err != nil {
				b.app.t.Fatal(err)
			}
		}
	}
	for _, f := range files {
		part, err := w.CreateFormFile(field, f.Name)
		if err != nil {
			b.app.t.Fatal(err)
		}
		if _, err := part.Write(f.Content); err != nil {
			b.app.t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		b.app.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, b.app.URL+path, &body)
	if err != nil {
		b.app.t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", b.app.URL)
	return b.do(req)
}

func (b *Browser) do(req *http.Request) Page {
	b.app.t.Helper()
	p, err := b.send(req)
	if err != nil {
		b.app.t.Fatal(err)
	}
	return p
}

// send makes the request, follows any redirect and reads the page it ends
// on.
func (b *Browser) send(req *http.Request) (Page, error) {
	var cookies []string
	client := *b.client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		cookies = append(cookies, next.Response.Header.Values("Set-Cookie")...)
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return Page{}, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return Page{}, fmt.Errorf("%s %s: read the page: %w", req.Method, req.URL.Path, err)
	}
	cookies = append(cookies, res.Header.Values("Set-Cookie")...)
	return Page{
		Status:  res.StatusCode,
		Path:    res.Request.URL.Path,
		Body:    string(body),
		Header:  res.Header,
		Cookies: cookies,
	}, nil
}

// SetUp runs the setup screen with password and name.
func (b *Browser) SetUp(password, name string) Page {
	b.app.t.Helper()
	return b.Post("/setup", url.Values{"password": {password}, "confirm": {password}, "name": {name}})
}

// SignIn submits the sign-in form.
func (b *Browser) SignIn(password string) Page {
	b.app.t.Helper()
	return b.Post("/signin", url.Values{"password": {password}})
}

// SignOut presses "Sign out".
func (b *Browser) SignOut() Page {
	b.app.t.Helper()
	return b.Post("/signout", nil)
}

var (
	tags   = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>|<[^>]*>`)
	spaces = regexp.MustCompile(`\s+`)
)

// Text is the page's text as a reader sees it, with tags removed and runs of
// white space collapsed to one space.
func (p Page) Text() string {
	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(p.Body, " ")), " "))
}

// Shows fails the test unless the page's text has each of want.
func (p Page) Shows(t testing.TB, want ...string) {
	t.Helper()
	text := p.Text()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("page %s does not show %q. It shows:\n%s", p.Path, w, text)
		}
	}
}

// Lacks fails the test if the page's text has any of unwanted.
func (p Page) Lacks(t testing.TB, unwanted ...string) {
	t.Helper()
	text := p.Text()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("page %s shows %q and should not. It shows:\n%s", p.Path, u, text)
		}
	}
}

// Copy returns a new browser holding this browser's cookies, as if someone
// copied its session cookie to another computer.
func (b *Browser) Copy() *Browser {
	b.app.t.Helper()
	c := b.app.Browser()
	u, err := url.Parse(b.app.URL)
	if err != nil {
		b.app.t.Fatal(err)
	}
	c.client.Jar.SetCookies(u, b.client.Jar.Cookies(u))
	return c
}

// App is the app this browser opens.
func (b *Browser) App() *App { return b.app }
