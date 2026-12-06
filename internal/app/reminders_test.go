package app_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

// withReminder is the Prices tab's row for s with months typed in the
// "Remind after (months)" field.
func withReminder(s service, months string) url.Values {
	form := s.form()
	form.Set("reminder", months)
	return form
}

func TestThePricesTabSavesAndShowsAReminder(t *testing.T) {
	_, b := setUp(t)
	b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, " 6 "))
	b.Post("/prices", withReminder(service{"Tire rotation", "30", "0"}, ""))
	p := b.Get("/prices")
	_, rows := prices(t, p)
	if got := strings.Join(rows, "\n"); got != "Oil change | 85.00 | 38.00 | +$47.00 | 6\nTire rotation | 30.00 | 0.00 | +$30.00" {
		t.Errorf("the price list is\n%s", got)
	}
	p.Shows(t, "A service with a reminder shows its vehicles as due once that many months have passed.")

	// Saving the row changes the reminder, and a blank one takes it off.
	b.Post(servicePath(t, p, "Oil change"), withReminder(service{"Oil change", "85", "38"}, "12"))
	p = b.Post(servicePath(t, p, "Tire rotation"), withReminder(service{"Tire rotation", "30", "0"}, "1"))
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Oil change | 85.00 | 38.00 | +$47.00 | 12\nTire rotation | 30.00 | 0.00 | +$30.00 | 1" {
		t.Errorf("after saving, the price list is %v", rows)
	}
	p = b.Post(servicePath(t, p, "Oil change"), withReminder(service{"Oil change", "85", "38"}, ""))
	if _, rows := prices(t, p); rows[0] != "Oil change | 85.00 | 38.00 | +$47.00" {
		t.Errorf("after clearing the reminder, the row is %q", rows[0])
	}
}

func TestThePricesTabRefusesAReminderThatIsNotAWholeNumberOfMonths(t *testing.T) {
	_, b := setUp(t)
	for _, typed := range []string{"0", "-3", "1.5", "six", "1000"} {
		p := b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, typed))
		if p.Status != http.StatusUnprocessableEntity {
			t.Fatalf("a reminder of %q got status %d, want 422", typed, p.Status)
		}
		p.Shows(t, "Type the reminder as a whole number of months from 1 to 999, like 6, or leave it blank.")
		if !strings.Contains(p.Body, `name="reminder" inputmode="numeric" value="`+html.EscapeString(typed)+`"`) {
			t.Errorf("the new-service row lost the reminder %q", typed)
		}
	}
	if _, rows := prices(t, b.Get("/prices")); len(rows) != 0 {
		t.Errorf("a refused service was saved: %v", rows)
	}
}

// setDate moves the test clock to the morning of date, given as 2026-11-21,
// and signs b in again, since a session lasts 30 days.
func setDate(t *testing.T, a *apptest.App, b *apptest.Browser, date string) {
	t.Helper()
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		t.Fatal(err)
	}
	a.Clock.Advance(d.Add(9 * time.Hour).Sub(a.Clock.Now()))
	b.SignIn(password)
}

var (
	firstTab = regexp.MustCompile(`(?s)<a class="tab[^"]*" href="/vehicles"[^>]*>(.*?)</a>`)
	dueTag   = regexp.MustCompile(`<span class="tag">(Due: [^<]*)</span>`)
)

// reminders opens the vehicle page at vehiclePath and reads what it says
// about reminders: the first tab, the vehicle's row in the vehicle list and
// each "Due" in the vehicle's heading, joined by " | ".
func reminders(t *testing.T, b *apptest.Browser, vehiclePath string) string {
	t.Helper()
	p := b.Get(vehiclePath)
	tab := firstTab.FindStringSubmatch(p.Body)
	row := regexp.MustCompile(`(?s)<a class="srow[^"]*" href="` + vehiclePath + `"[^>]*>(.*?)</a>`).FindStringSubmatch(p.Body)
	if tab == nil || row == nil {
		t.Fatalf("%s has no first tab or no row in the vehicle list", vehiclePath)
	}
	seen := []string{text(tab[1]), text(row[1])}
	for _, m := range dueTag.FindAllStringSubmatch(p.Body, -1) {
		seen = append(seen, text(m[1]))
	}
	return strings.Join(seen, " | ")
}

func TestAVehicleIsDueFromTheDayItsReminderRunsOut(t *testing.T) {
	for _, tc := range []struct {
		name           string
		reminder, done string
		// dueOn is the first day the Accord is due, before is the day before,
		// and heading is what its heading says on dueOn.
		before, dueOn, heading string
	}{
		{"six months from May 23", "6", "2026-05-23", "2026-11-22", "2026-11-23", "Due: Oil change, last done 6 months ago"},
		{"a month end", "6", "2026-08-31", "2027-02-27", "2027-02-28", "Due: Oil change, last done 6 months ago"},
		{"a leap year", "6", "2027-08-31", "2028-02-28", "2028-02-29", "Due: Oil change, last done 6 months ago"},
		{"one month", "1", "2026-10-31", "2026-11-29", "2026-11-30", "Due: Oil change, last done 1 month ago"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := setUp(t)
			b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, tc.reminder))
			accordPage := addVehicle(t, b, accord).Path
			logJob(t, b, accordPage, job{date: tc.done, services: []string{"Oil change"}})

			setDate(t, a, b, tc.before)
			if got := reminders(t, b, accordPage); got != "Vehicles & jobs | 2014 Honda Accord" {
				t.Errorf("the day before, the page shows %q", got)
			}
			setDate(t, a, b, tc.dueOn)
			if got, want := reminders(t, b, accordPage), "Vehicles & jobs 1 due | 2014 Honda Accord due | "+tc.heading; got != want {
				t.Errorf("on the day, the page shows %q, want %q", got, want)
			}
		})
	}
}

func TestOnlyAServiceWithAReminderThatAVehicleHadReminds(t *testing.T) {
	_, b := setUp(t)
	b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, "6"))
	b.Post("/prices", withReminder(service{"Brake pads", "220", "90"}, "6"))
	accordPage := addVehicle(t, b, accord).Path
	tacomaPage := addVehicle(t, b, tacoma).Path
	f150Page := addVehicle(t, b, f150).Path
	// Tire rotation joins the price list from the job, with no reminder.
	logJob(t, b, accordPage, job{date: "2026-01-10", services: []string{"Tire rotation", "Brake pads"}})
	logJob(t, b, tacomaPage, job{date: "2026-01-10", services: []string{"Oil change"}})
	logJob(t, b, f150Page, job{date: "2026-01-10", services: []string{"Oil change"}})

	// The Accord never had an oil change.
	if got := reminders(t, b, accordPage); got != "Vehicles & jobs 3 due | 2014 Honda Accord due | Due: Brake pads, last done 10 months ago" {
		t.Errorf("the Accord's page shows %q", got)
	}
	archive(t, b, f150Page)
	if got := reminders(t, b, f150Page); got != "Vehicles & jobs 2 due | Ford F-150 archived" {
		t.Errorf("once archived, the F-150's page shows %q", got)
	}
	removeService(t, b, "Brake pads")
	if got := reminders(t, b, accordPage); got != "Vehicles & jobs 1 due | 2014 Honda Accord" {
		t.Errorf("with Brake pads removed, the Accord's page shows %q", got)
	}
	// Brought back, Brake pads has its old reminder.
	b.Post("/prices", withReminder(service{"Brake pads", "", ""}, ""))
	if got := reminders(t, b, accordPage); got != "Vehicles & jobs 2 due | 2014 Honda Accord due | Due: Brake pads, last done 10 months ago" {
		t.Errorf("with Brake pads back, the Accord's page shows %q", got)
	}
}

func TestLoggingTheServiceAgainClearsTheMarkAndChangingThatJobBringsItBack(t *testing.T) {
	_, b := setUp(t)
	b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, "6"))
	accordPage := addVehicle(t, b, accord).Path
	logJob(t, b, accordPage, job{date: "2026-03-22", services: []string{"Oil change"}})
	// Nov 21 is a day short of eight months.
	due := "Vehicles & jobs 1 due | 2014 Honda Accord due | Due: Oil change, last done 7 months ago"
	notDue := "Vehicles & jobs | 2014 Honda Accord"
	if got := reminders(t, b, accordPage); got != due {
		t.Errorf("before the second oil change, the page shows %q", got)
	}

	p := logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Oil change"}})
	if got := reminders(t, b, accordPage); got != notDue {
		t.Errorf("after the second oil change, the page shows %q", got)
	}
	p = editJob(t, b, p, 1002, job{date: "2026-11-21", services: []string{"Tire rotation"}})
	if got := reminders(t, b, accordPage); got != due {
		t.Errorf("with job 1002 changed to a tire rotation, the page shows %q", got)
	}
	p = editJob(t, b, p, 1002, job{date: "2026-11-21", services: []string{"Oil change"}})
	b.Post(jobFormAction(t, openJobLink(t, b, p, 1002, "Delete")), nil)
	if got := reminders(t, b, accordPage); got != due {
		t.Errorf("with job 1002 deleted, the page shows %q", got)
	}
}

func TestEveryTabCountsTheVehiclesDue(t *testing.T) {
	_, b := setUp(t)
	b.Post("/prices", withReminder(service{"Oil change", "85", "38"}, "6"))
	b.Post("/prices", withReminder(service{"Brake pads", "220", "90"}, "3"))
	addVehicle(t, b, tacoma)
	// The Accord is due for two services, and counts once.
	logJob(t, b, addVehicle(t, b, accord).Path, job{date: "2026-05-01", services: []string{"Oil change", "Brake pads"}})
	logJob(t, b, addVehicle(t, b, f150).Path, job{date: "2026-05-01", services: []string{"Oil change"}})

	want := []group{{"Dee Rowan", []string{"Ford F-150 due"}}, {"Marcus Bell", []string{"2008 Toyota Tacoma", "2014 Honda Accord due"}}}
	if got := vehicleList(t, b.Get("/vehicles")); !sameList(got, want) {
		t.Errorf("the vehicle list is %v, want %v", got, want)
	}
	for _, path := range tabPaths {
		var got string
		if tab := firstTab.FindStringSubmatch(b.Get(path).Body); tab != nil {
			got = text(tab[1])
		}
		if got != "Vehicles & jobs 2 due" {
			t.Errorf("on %s the first tab reads %q", path, got)
		}
	}
}
