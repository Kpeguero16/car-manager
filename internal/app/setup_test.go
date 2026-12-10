package app_test

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// The five tabs, as the shell names them, and their addresses.
var (
	tabs     = []string{"Vehicles & jobs", "Money", "Prices", "Export", "Settings"}
	tabPaths = []string{"/vehicles", "/money", "/prices", "/export", "/settings"}
)

// tabLink is a tab in the top bar. Its second group is set on the open tab.
var tabLink = regexp.MustCompile(`<a class="tab[^"]*" href="([^"]*)"( aria-current="page")?>`)

// checkTopBar fails the test unless the top bar on p links to tabPaths, in
// order, with p's own tab open. A tab the app adds fails it until tabPaths
// has it, so every test that loops over tabPaths opens the new tab too.
func checkTopBar(t *testing.T, p apptest.Page) {
	t.Helper()
	var links []string
	var open string
	for _, m := range tabLink.FindAllStringSubmatch(p.Body, -1) {
		links = append(links, m[1])
		if m[2] != "" {
			open = m[1]
		}
	}
	if !slices.Equal(links, tabPaths) || open != p.Path {
		t.Errorf("the top bar on %s links to %v with %q open, want %v with %q open", p.Path, links, open, tabPaths, p.Path)
	}
}

func TestEveryAddressLeadsToSetupWhileNoPasswordIsSet(t *testing.T) {
	a := apptest.New(t)
	b := a.Browser()
	for _, path := range slices.Concat([]string{"/", "/signin", "/no-such-page"}, tabPaths) {
		p := b.Follow(path)
		if p.Path != "/setup" || p.Status != http.StatusOK {
			t.Errorf("GET %s ended on %s with status %d, want /setup with 200", path, p.Path, p.Status)
			continue
		}
		p.Shows(t, "Password", "Password again", "Name on printouts")
		p.Lacks(t, "Sign out")
	}
}

func TestSetupRefusesAFormWithAMistake(t *testing.T) {
	for _, tc := range []struct {
		name, password, confirm, printoutName, message string
	}{
		{"seven characters", "1234567", "1234567", "Main Street Garage", "The password needs at least 8 characters."},
		{"not matching", "correct horse", "correct house", "Main Street Garage", "The two passwords don't match."},
		{"no name", "correct horse", "correct horse", "  ", "Type the name that goes on your printouts."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := apptest.New(t)
			b := a.Browser()
			p := b.Post("/setup", url.Values{"password": {tc.password}, "confirm": {tc.confirm}, "name": {tc.printoutName}})
			if p.Path != "/setup" {
				t.Fatalf("ended on %s, want the setup screen", p.Path)
			}
			p.Shows(t, tc.message)
			if !strings.Contains(p.Body, `value="`+tc.printoutName+`"`) {
				t.Errorf("the name on printouts was not kept in the form")
			}
			// Nothing was saved, so the app still asks for setup.
			if p := b.Follow("/vehicles"); p.Path != "/setup" {
				t.Errorf("after a refused setup, /vehicles ended on %s, want /setup", p.Path)
			}
		})
	}
}

func TestSetupSignsInAndShowsTheFiveTabs(t *testing.T) {
	a := apptest.New(t)
	b := a.Browser()
	p := b.SetUp("correct horse", "Main Street Garage")
	if p.Status != http.StatusOK || p.Path != "/vehicles" {
		t.Fatalf("setup ended on %s with status %d, want /vehicles with 200", p.Path, p.Status)
	}
	p.Shows(t, tabs...)
	p.Shows(t, "Sign out")
	checkTopBar(t, p)
	// Setup landed on the first tab. Open the other four.
	for _, path := range tabPaths[1:] {
		p := b.Follow(path)
		if p.Path != path || p.Status != http.StatusOK {
			t.Errorf("GET %s ended on %s with status %d", path, p.Path, p.Status)
		}
		p.Shows(t, tabs...)
		checkTopBar(t, p)
	}
}

func TestSetupRunsOnlyOnce(t *testing.T) {
	a := apptest.New(t)
	a.Browser().SetUp("correct horse", "Main Street Garage")

	// Someone else on the network tries to set a new password.
	other := a.Browser()
	p := other.SetUp("stolen password", "Someone Else")
	if p.Path != "/signin" {
		t.Errorf("a second setup ended on %s, want the sign-in page", p.Path)
	}
	if p := a.Browser().SignIn("stolen password"); p.Path != "/signin" {
		t.Errorf("the second setup's password signs in, so setup ran twice")
	}
	if p := a.Browser().SignIn("correct horse"); p.Path != "/vehicles" {
		t.Errorf("the first setup's password no longer signs in; ended on %s", p.Path)
	}
}
