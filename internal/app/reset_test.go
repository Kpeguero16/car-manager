package app_test

import (
	"context"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

// garage builds the program and runs it with args, as the mechanic runs it
// inside the container.
func garage(t *testing.T, args ...string) string {
	t.Helper()
	name := "garage"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", bin, "garage/cmd/garage").CombinedOutput(); err != nil {
		t.Fatalf("build the program: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("garage %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func TestTheResetCommandLeadsBackToSetupWithTheNameKept(t *testing.T) {
	a, b := setUp(t)
	b.Post("/settings/name", url.Values{"name": {"Elm Road Motors"}})
	accordPage := addVehicle(t, b, accord).Path
	logJob(t, b, accordPage, job{date: "2026-11-20", services: []string{"Oil change"}, odometer: "84250", spent: "12.50", charged: "45"})
	before := vehicleList(t, b.Get("/vehicles"))
	if len(before) == 0 {
		t.Fatal("the vehicle list is empty before the reset")
	}
	jobsBefore := jobRows(t, b.Get(accordPage))
	if len(jobsBefore) != 1 {
		t.Fatalf("the Accord has %d jobs before the reset, want 1", len(jobsBefore))
	}
	other := a.Browser()
	other.SignIn(password)
	for i := 0; i < 5; i++ {
		a.Browser().SignIn("wrong horse")
	}

	// The app keeps running while the command runs, as in the container.
	garage(t, "reset-password", "-data", a.DataDir)

	for _, br := range []*apptest.Browser{b, other, a.Browser()} {
		p := br.Follow("/vehicles")
		if p.Path != "/setup" {
			t.Fatalf("after the reset, /vehicles ended on %s, want /setup", p.Path)
		}
		if !strings.Contains(p.Body, `value="Elm Road Motors"`) {
			t.Errorf("the setup screen does not have the name on printouts filled in")
		}
	}

	b.SetUp("battery staple", "Elm Road Motors")
	if after := vehicleList(t, b.Get("/vehicles")); !sameList(after, before) {
		t.Errorf("the reset changed the vehicle list from %v to %v", before, after)
	}
	if after := jobRows(t, b.Get(accordPage)); !sameRows(after, jobsBefore) {
		t.Errorf("the reset changed the Accord's jobs from %v to %v", jobsBefore, after)
	}
	if p := other.Follow("/vehicles"); p.Path != "/signin" {
		t.Errorf("a browser signed in before the reset opens /vehicles after the new setup; it ended on %s", p.Path)
	}
	if p := a.Browser().SignIn(password); p.Path != "/signin" {
		t.Errorf("the password from before the reset still signs in")
	}
	if p := a.Browser().SignIn("battery staple"); p.Path != "/vehicles" {
		t.Errorf("the reset did not clear the wait after wrong guesses; sign-in ended on %s", p.Path)
	}
	if !strings.Contains(b.Get("/settings").Body, `value="Elm Road Motors"`) {
		t.Errorf("Settings lost the name on printouts")
	}
}
