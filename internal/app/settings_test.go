package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"garage/internal/apptest"
)

func TestSettingsShowsTheNameOnPrintoutsAndChangesIt(t *testing.T) {
	_, b := setUp(t)
	p := b.Get("/settings")
	if !strings.Contains(p.Body, `value="Main Street Garage"`) {
		t.Fatalf("Settings does not show the name typed on the setup screen:\n%s", p.Text())
	}

	p = b.Post("/settings/name", url.Values{"name": {"  "}})
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("a blank name got status %d, want 422", p.Status)
	}
	p.Shows(t, "Type the name that goes on your printouts.")

	p = b.Post("/settings/name", url.Values{"name": {"Elm Road Motors"}})
	if p.Path != "/settings" || p.Status != http.StatusOK {
		t.Fatalf("saving the name ended on %s with status %d", p.Path, p.Status)
	}
	p.Shows(t, "Saved the name on printouts.")
	if !strings.Contains(b.Get("/settings").Body, `value="Elm Road Motors"`) {
		t.Errorf("Settings does not show the changed name")
	}
}

func TestSettingsShowsTheAppsVersion(t *testing.T) {
	_, b := setUp(t)
	b.Get("/settings").Shows(t, "Version "+apptest.Version)
}

func TestChangingThePasswordSignsOutEveryOtherBrowser(t *testing.T) {
	a, b := setUp(t)
	other := a.Browser()
	other.SignIn(password)

	change := func(current, next, again string) apptest.Page {
		return b.Post("/settings/password", url.Values{"current": {current}, "password": {next}, "confirm": {again}})
	}
	for _, tc := range []struct{ current, next, again, message string }{
		{"wrong horse", "battery staple", "battery staple", "The current password is wrong."},
		{password, "1234567", "1234567", "The password needs at least 8 characters."},
		{password, "battery staple", "battery stable", "The two passwords don't match."},
	} {
		p := change(tc.current, tc.next, tc.again)
		if p.Path != "/settings/password" || p.Status != http.StatusUnprocessableEntity {
			t.Errorf("%q ended on %s with status %d, want a 422", tc.message, p.Path, p.Status)
		}
		p.Shows(t, tc.message)
	}
	if p := other.Follow("/vehicles"); p.Path != "/vehicles" {
		t.Fatalf("a refused change signed the other browser out")
	}

	p := change(password, "battery staple", "battery staple")
	if p.Path != "/settings" {
		t.Fatalf("changing the password ended on %s", p.Path)
	}
	p.Shows(t, "Changed the password. Every other browser is signed out.")
	if p := b.Follow("/vehicles"); p.Path != "/vehicles" {
		t.Errorf("the browser that changed the password was signed out")
	}
	if p := other.Follow("/vehicles"); p.Path != "/signin" {
		t.Errorf("the other browser is still signed in; /vehicles ended on %s", p.Path)
	}
	if p := a.Browser().SignIn(password); p.Path != "/signin" {
		t.Errorf("the old password still signs in")
	}
	if p := a.Browser().SignIn("battery staple"); p.Path != "/vehicles" {
		t.Errorf("the new password does not sign in; ended on %s", p.Path)
	}
}

func TestAWrongCurrentPasswordInSettingsCountsAsAWrongGuess(t *testing.T) {
	a, b := setUp(t)
	for i := 0; i < 5; i++ {
		b.Post("/settings/password", url.Values{"current": {"wrong horse"}, "password": {"battery staple"}, "confirm": {"battery staple"}})
	}
	p := a.Browser().SignIn(password)
	if p.Status != http.StatusTooManyRequests {
		t.Errorf("after five wrong current passwords in Settings, sign-in got status %d, want 429", p.Status)
	}
}
