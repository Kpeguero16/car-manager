package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

const password = "correct horse"

// setUp returns a running app that has been set up, and the browser that
// set it up, which is signed in.
func setUp(t *testing.T) (*apptest.App, *apptest.Browser) {
	t.Helper()
	a := apptest.New(t)
	return a, setUpApp(t, a)
}

// setUpApp sets up the running app a, and returns the browser that set it
// up, which is signed in.
func setUpApp(t *testing.T, a *apptest.App) *apptest.Browser {
	t.Helper()
	b := a.Browser()
	if p := b.SetUp(password, "Main Street Garage"); p.Path != "/vehicles" {
		t.Fatalf("setup ended on %s", p.Path)
	}
	return b
}

func TestARequestWithoutASessionGetsTheSignInPage(t *testing.T) {
	a, _ := setUp(t)
	b := a.Browser()
	for _, path := range slices.Concat([]string{"/", "/setup", "/no-such-page"}, tabPaths) {
		p := b.Follow(path)
		if p.Path != "/signin" || p.Status != http.StatusOK {
			t.Errorf("GET %s with no session ended on %s with status %d, want /signin with 200", path, p.Path, p.Status)
		}
		p.Shows(t, "Sign in", "Password")
		p.Lacks(t, "Sign out", "Vehicles & jobs", "Money")
	}
}

func TestTheRightPasswordSignsInAndAWrongOneShowsAMessage(t *testing.T) {
	a, _ := setUp(t)
	b := a.Browser()

	p := b.SignIn("wrong horse")
	if p.Path != "/signin" || p.Status != http.StatusUnauthorized {
		t.Fatalf("a wrong password ended on %s with status %d, want /signin with 401", p.Path, p.Status)
	}
	p.Shows(t, "That password is wrong.")
	p.Lacks(t, "Sign out")
	if p := b.Follow("/vehicles"); p.Path != "/signin" {
		t.Errorf("after a wrong password, /vehicles ended on %s", p.Path)
	}

	p = b.SignIn(password)
	if p.Path != "/vehicles" || p.Status != http.StatusOK {
		t.Fatalf("the right password ended on %s with status %d, want /vehicles with 200", p.Path, p.Status)
	}
	p.Shows(t, tabs...)
}

func TestTheSessionCookieIsHttpOnlyAndSameSiteLaxAndLasts30Days(t *testing.T) {
	a := apptest.New(t)
	pages := map[string]apptest.Page{"setup": a.Browser().SetUp(password, "Main Street Garage")}
	pages["sign-in"] = a.Browser().SignIn(password)
	for name, p := range pages {
		cookie := sessionCookie(p)
		if cookie == "" {
			t.Fatalf("%s set no session cookie; cookies: %q", name, p.Cookies)
		}
		for _, want := range []string{"HttpOnly", "SameSite=Lax", "Max-Age=2592000", "Path=/"} {
			if !strings.Contains(cookie, want) {
				t.Errorf("%s cookie %q lacks %s", name, cookie, want)
			}
		}
	}

	// A second setup is refused and hands out no session.
	if c := sessionCookie(a.Browser().SetUp("other password", "Someone Else")); c != "" {
		t.Errorf("a refused second setup set a session cookie: %s", c)
	}
}

func sessionCookie(p apptest.Page) string {
	for _, c := range p.Cookies {
		if strings.HasPrefix(c, "garage_session=") {
			return c
		}
	}
	return ""
}

func TestTheSessionEnds30DaysAfterSignIn(t *testing.T) {
	a, _ := setUp(t)
	// Sign in part way through a second, so a session end rounded to the
	// second would show.
	a.Clock.Advance(1500 * time.Millisecond)
	b := a.Browser()
	if p := b.SignIn(password); p.Path != "/vehicles" {
		t.Fatalf("sign-in ended on %s", p.Path)
	}

	a.Clock.Advance(30*24*time.Hour - time.Millisecond)
	if p := b.Follow("/vehicles"); p.Path != "/vehicles" {
		t.Fatalf("one millisecond before 30 days, /vehicles ended on %s", p.Path)
	}
	a.Clock.Advance(time.Millisecond)
	if p := b.Follow("/vehicles"); p.Path != "/signin" {
		t.Fatalf("at 30 days, /vehicles ended on %s, want /signin", p.Path)
	}
	if p := b.SignIn(password); p.Path != "/vehicles" {
		t.Errorf("signing in again after the session ended landed on %s", p.Path)
	}
}

func TestTwoBrowsersCanBeSignedInAndSignOutEndsOnlyThatBrowser(t *testing.T) {
	a, first := setUp(t)
	second := a.Browser()
	if p := second.SignIn(password); p.Path != "/vehicles" {
		t.Fatalf("the second browser's sign-in ended on %s", p.Path)
	}
	if p := first.Follow("/money"); p.Path != "/money" {
		t.Fatalf("the first browser was signed out when the second signed in")
	}

	copied := first.Copy()
	p := first.SignOut()
	if p.Path != "/signin" {
		t.Errorf("Sign out ended on %s, want /signin", p.Path)
	}
	if p := first.Follow("/vehicles"); p.Path != "/signin" {
		t.Errorf("after Sign out, /vehicles ended on %s, want /signin", p.Path)
	}
	if p := copied.Follow("/vehicles"); p.Path != "/signin" {
		t.Errorf("after Sign out, a copy of the old session cookie still opens /vehicles; it ended on %s", p.Path)
	}
	if p := second.Follow("/vehicles"); p.Path != "/vehicles" {
		t.Errorf("signing out the first browser signed out the second; it ended on %s", p.Path)
	}
}

func TestWrongPasswordsAreSlowedDownAfterFiveInARow(t *testing.T) {
	a, _ := setUp(t)
	b := a.Browser()
	wrong := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			if p := b.SignIn("wrong horse"); p.Status != http.StatusUnauthorized {
				t.Fatalf("wrong guess %d got status %d, want 401", i+1, p.Status)
			}
		}
	}
	refused := func(wait string) {
		t.Helper()
		p := b.SignIn(password)
		if p.Status != http.StatusTooManyRequests || sessionCookie(p) != "" {
			t.Fatalf("got status %d and cookie %q, want the guess refused with 429", p.Status, sessionCookie(p))
		}
		p.Shows(t, "Too many wrong passwords. Try again in "+wait+".")
	}

	wrong(5)
	refused("1 minute")
	a.Clock.Advance(59 * time.Second)
	refused("1 minute")

	a.Clock.Advance(time.Second)

	// A guess refused during a wait does not count. Each wrong guess after a
	// wait doubles it, up to 15 minutes.
	for _, wait := range []int{2, 4, 8, 15} {
		wrong(1)
		refused(fmt.Sprintf("%d minutes", wait))
		a.Clock.Advance(time.Duration(wait)*time.Minute - time.Second)
		refused("1 minute")
		a.Clock.Advance(time.Second)
	}
	if p := b.SignIn(password); p.Path != "/vehicles" {
		t.Fatalf("after the 15-minute wait, the right password ended on %s", p.Path)
	}

	// The right password reset the count: five more wrong guesses wait one
	// minute again.
	b = a.Browser()
	wrong(5)
	refused("1 minute")

	// A clock set back an hour, as after a time fix at boot, does not make
	// the wait longer.
	a.Clock.Advance(-time.Hour)
	refused("1 minute")
	a.Clock.Advance(time.Minute)
	if p := b.SignIn(password); p.Path != "/vehicles" {
		t.Errorf("a minute after the clock was set back, the right password ended on %s", p.Path)
	}
}
