package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// The five tabs, as the shell names them.
var tabs = []string{"Vehicles & jobs", "Money", "Prices", "Export", "Settings"}

func TestEveryAddressLeadsToSetupWhileNoPasswordIsSet(t *testing.T) {
	a := apptest.New(t)
	b := a.Browser()
	for _, path := range []string{"/", "/vehicles", "/money", "/prices", "/export", "/settings", "/signin", "/no-such-page"} {
		p := b.Get(path)
		if p.Path != "/setup" || p.Status != http.StatusOK {
			t.Errorf("GET %s ended on %s with status %d, want /setup with 200", path, p.Path, p.Status)
			continue
		}
		p.Shows(t, "Password", "Password again", "Name on printouts")
		p.Lacks(t, "Sign out")
	}
}

func TestSetupRefusesAShortPasswordAndPasswordsThatDoNotMatch(t *testing.T) {
	for _, tc := range []struct {
		name, password, confirm, message string
	}{
		{"seven characters", "1234567", "1234567", "The password needs at least 8 characters."},
		{"not matching", "correct horse", "correct house", "The two passwords don't match."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := apptest.New(t)
			b := a.Browser()
			p := b.Post("/setup", url.Values{"password": {tc.password}, "confirm": {tc.confirm}, "name": {"Main Street Garage"}})
			if p.Path != "/setup" {
				t.Fatalf("ended on %s, want the setup screen", p.Path)
			}
			p.Shows(t, tc.message)
			if got := p.Body; !contains(got, `value="Main Street Garage"`) {
				t.Errorf("the name on printouts was not kept in the form")
			}
			// Nothing was saved, so the app still asks for setup.
			if p := b.Get("/vehicles"); p.Path != "/setup" {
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
	for _, path := range []string{"/money", "/prices", "/export", "/settings"} {
		p := b.Get(path)
		if p.Path != path || p.Status != http.StatusOK {
			t.Errorf("GET %s ended on %s with status %d", path, p.Path, p.Status)
		}
		p.Shows(t, tabs...)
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

func contains(s, sub string) bool { return strings.Contains(s, sub) }
