package app_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// dataFiles returns every file in the data folder, joined. The database may
// hold recent writes in its write-ahead log, so both files count.
func dataFiles(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		all.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

func TestTheAppStoresThePasswordOnlyAsASlowSaltedHash(t *testing.T) {
	a, _ := setUp(t)
	files := dataFiles(t, a.DataDir)
	if strings.Contains(files, password) {
		t.Errorf("the data folder holds the password as typed")
	}
	// An argon2id hash in the PHC string format, which carries its salt.
	hash := regexp.MustCompile(`\$argon2id\$v=\d+\$m=\d+,t=\d+,p=\d+\$[A-Za-z0-9+/]{16,}\$[A-Za-z0-9+/]{16,}`)
	if !hash.MatchString(files) {
		t.Errorf("the data folder holds no argon2id hash with a salt")
	}
}

func TestAPostFromAnotherOriginIsRefused(t *testing.T) {
	for _, origin := range []string{"", "http://evil.example", "https://" + "127.0.0.1", "null"} {
		t.Run("origin "+origin, func(t *testing.T) {
			a := apptest.New(t)
			b := a.Browser()
			form := url.Values{"password": {password}, "confirm": {password}, "name": {"Main Street Garage"}}
			if p := b.PostFrom(origin, "/setup", form); p.Status != http.StatusForbidden {
				t.Errorf("setup from origin %q got status %d, want 403", origin, p.Status)
			}
			if p := b.Get("/vehicles"); p.Path != "/setup" {
				t.Fatalf("the refused setup was saved anyway; /vehicles ended on %s", p.Path)
			}

			b.SetUp(password, "Main Street Garage")
			if p := b.PostFrom(origin, "/signout", nil); p.Status != http.StatusForbidden {
				t.Errorf("sign out from origin %q got status %d, want 403", origin, p.Status)
			}
			if p := b.Get("/vehicles"); p.Path != "/vehicles" {
				t.Errorf("the refused sign out signed the browser out")
			}
			if p := a.Browser().PostFrom(origin, "/signin", url.Values{"password": {password}}); p.Status != http.StatusForbidden || sessionCookie(p) != "" {
				t.Errorf("sign in from origin %q got status %d and cookie %q, want 403 and none", origin, p.Status, sessionCookie(p))
			}
		})
	}
}

// everyPage returns the setup page, the sign-in page and each tab, and the
// signed-in browser that opened the tabs.
func everyPage(t *testing.T) ([]apptest.Page, *apptest.Browser) {
	t.Helper()
	var pages []apptest.Page
	open := func(b *apptest.Browser, path string) {
		p := b.Get(path)
		if p.Path != path {
			t.Fatalf("GET %s ended on %s", path, p.Path)
		}
		pages = append(pages, p)
	}
	open(apptest.New(t).Browser(), "/setup")
	a, b := setUp(t)
	open(a.Browser(), "/signin")
	for _, path := range tabPaths {
		open(b, path)
	}
	return pages, b
}

func TestEveryPageFollowsTheComputersLightOrDarkSetting(t *testing.T) {
	pages, b := everyPage(t)
	for _, p := range pages {
		if !strings.Contains(p.Body, `<meta name="color-scheme" content="light dark">`) {
			t.Errorf("%s does not declare light and dark color schemes", p.Path)
		}
		if !strings.Contains(p.Body, `<link rel="stylesheet" href="/static/app.css">`) {
			t.Errorf("%s does not load the app's stylesheet", p.Path)
		}
	}
	css := b.Get("/static/app.css")
	if css.Status != http.StatusOK || !strings.Contains(css.Body, "@media (prefers-color-scheme: dark)") {
		t.Errorf("the stylesheet (status %d) has no dark colors", css.Status)
	}
}

func TestEveryPageLoadsItsStylesAndScriptsFromTheApp(t *testing.T) {
	pages, b := everyPage(t)
	ref := regexp.MustCompile(`(?i)\b(?:src|href|action)\s*=\s*"([^"]*)"`)
	for _, p := range pages {
		if csp := p.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s has Content-Security-Policy %q, want default-src 'self'", p.Path, csp)
		}
		for _, m := range ref.FindAllStringSubmatch(p.Body, -1) {
			if u := m[1]; !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") {
				t.Errorf("%s refers to %q, which is not on the app", p.Path, u)
				continue
			}
			if strings.HasPrefix(m[0], "action") {
				continue
			}
			if r := b.Get(m[1]); r.Status != http.StatusOK {
				t.Errorf("%s refers to %s, which returns %d", p.Path, m[1], r.Status)
			}
		}
	}
}

func TestTheDatabaseUsesWriteAheadLogModeAndSurvivesARestart(t *testing.T) {
	a, _ := setUp(t)
	for _, name := range []string{"garage.db", "garage.db-wal"} {
		if _, err := os.Stat(filepath.Join(a.DataDir, name)); err != nil {
			t.Errorf("the data folder has no %s: %v", name, err)
		}
	}

	// Start the app again on the same folder. The upgrade step runs again
	// and finds nothing to do, and the password still works.
	a.Stop()
	again := apptest.StartIn(t, a.DataDir, a.Clock)
	b := again.Browser()
	if p := b.Get("/vehicles"); p.Path != "/signin" {
		t.Errorf("after a restart, /vehicles ended on %s, want /signin", p.Path)
	}
	if p := b.SignIn(password); p.Path != "/vehicles" {
		t.Errorf("after a restart, the password no longer signs in; ended on %s", p.Path)
	}
}
