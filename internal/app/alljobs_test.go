package app_test

import (
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

var (
	allJobsTable = regexp.MustCompile(`(?s)<table class="jobs all"[^>]*>(.*?)</table>`)
	allJobsTR    = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	// The cell with "Edit" and "Delete" has class "acts", and the "Parts
	// receipts" cell has class "rcs". Both are skipped.
	allJobsCell = regexp.MustCompile(`(?s)<t[dh](?: class="([^"]*)")?[^>]*>(.*?)</t[dh]>`)
	allJobsFoot = regexp.MustCompile(`(?s)<p class="foot[^"]*"[^>]*>(.*?)</p>`)
)

// text is s as a reader sees it, with tags removed and spaces collapsed.
func text(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(s, " "))), " ")
}

// allJobsRows reads the "All jobs" list, top row first, with its cells
// joined by " | ". A month's row comes before its jobs. The header row is
// left out.
func allJobsRows(t *testing.T, p apptest.Page) []string {
	t.Helper()
	table := allJobsTable.FindStringSubmatch(p.Body)
	if table == nil {
		return nil
	}
	var rows []string
	for _, tr := range allJobsTR.FindAllStringSubmatch(table[1], -1) {
		if strings.Contains(tr[1], "<th") {
			continue
		}
		var cells []string
		for _, td := range allJobsCell.FindAllStringSubmatch(tr[1], -1) {
			if !strings.Contains(td[1], "acts") && !strings.Contains(td[1], "rcs") {
				cells = append(cells, text(td[2]))
			}
		}
		rows = append(rows, strings.Join(cells, " | "))
	}
	return rows
}

// allJobsTotals reads the totals under the "All jobs" list.
func allJobsTotals(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := allJobsFoot.FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no totals under the jobs", p.Path)
	}
	return text(m[1])
}

func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s is\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAllJobsListsEveryJobByMonthWithTotals(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95", note: "Drain plug was loose"})
	logJob(t, b, f150Page, job{date: "2026-10-02", services: []string{"Battery"}, spent: "150", charged: "140"})
	logJob(t, b, accordPage, job{date: "2026-10-30", services: []string{"Brake pads", "Inspection"}, spent: "120", charged: "300"})
	logJob(t, b, f150Page, job{date: "2026-11-03", services: []string{"Wiper blades"}, spent: "18.40", charged: "35"})
	// The same month a year earlier is a month of its own.
	logJob(t, b, accordPage, job{date: "2025-11-20", services: []string{"Inspection"}, charged: "50"})

	p := b.Get("/vehicles")
	sameLines(t, "the list on All jobs", allJobsRows(t, p), []string{
		"November 2026 · 2 jobs | $59.77 | $130.00 | +$70.23",
		"Nov 18 | 2014 Honda Accord · Marcus Bell | Oil change Drain plug was loose | $41.37 | $95.00 | +$53.63",
		"Nov 3 | Ford F-150 · Dee Rowan | Wiper blades | $18.40 | $35.00 | +$16.60",
		"October 2026 · 2 jobs | $270.00 | $440.00 | +$170.00",
		"Oct 30 | 2014 Honda Accord · Marcus Bell | Brake pads, Inspection | $120.00 | $300.00 | +$180.00",
		"Oct 2 | Ford F-150 · Dee Rowan | Battery | $150.00 | $140.00 | −$10.00",
		"November 2025 · 1 job | $0.00 | $50.00 | +$50.00",
		"Nov 20 | 2014 Honda Accord · Marcus Bell | Inspection | $0.00 | $50.00 | +$50.00",
	})
	if got, want := allJobsTotals(t, p), "All jobs · 5 Spent $329.77 Charged $620.00 Profit +$290.23"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	// "All jobs" heads the vehicle list, marked as open, with its count.
	if !regexp.MustCompile(`<a class="srow all on" href="/vehicles" aria-current="page">All jobs <span[^>]*>5</span></a>`).MatchString(p.Body) {
		t.Errorf("the vehicle list has no open \"All jobs\" row counting 5 jobs")
	}
	// A vehicle's own page does not mark "All jobs" as open.
	if strings.Contains(b.Get(accordPage).Body, `class="srow all on"`) {
		t.Errorf("a vehicle's page marks \"All jobs\" as open")
	}
}

func TestAllJobsWithNoJobsSaysSo(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	p := b.Get("/vehicles")
	p.Shows(t, "No jobs yet.")
	if rows := allJobsRows(t, p); rows != nil {
		t.Errorf("with no jobs the list shows %v", rows)
	}
}

// logJobOnAllJobs fills in the job form on "All jobs", picking the vehicle
// with the given ID, or none for "", and saves it.
func logJobOnAllJobs(t *testing.T, b *apptest.Browser, vehicleID string, j job) apptest.Page {
	t.Helper()
	form := j.form()
	form.Set("vehicle", vehicleID)
	return b.Post("/jobs", form)
}

// idOf is the ID at the end of a vehicle's address.
func idOf(vehiclePath string) string { return strings.TrimPrefix(vehiclePath, "/vehicles/") }

// pickedVehicle is the vehicle the picker on "All jobs" shows, or "" for
// none.
func pickedVehicle(t *testing.T, p apptest.Page) string {
	t.Helper()
	picker := regexp.MustCompile(`(?s)<select name="vehicle"[^>]*>(.*?)</select>`).FindStringSubmatch(p.Body)
	if picker == nil {
		t.Fatalf("%s has no vehicle picker", p.Path)
	}
	m := regexp.MustCompile(`<option value="\d+" selected>([^<]*)</option>`).FindStringSubmatch(picker[1])
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

func TestTheFormOnAllJobsLogsJobsForSeveralVehiclesInARow(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	addVehicle(t, b, tacoma)
	f150Page := addVehicle(t, b, f150).Path

	// The picker groups the vehicles by customer.
	p := b.Get("/vehicles")
	picker := regexp.MustCompile(`(?s)<select name="vehicle".*?</select>`).FindString(p.Body)
	groups := regexp.MustCompile(`<optgroup label="([^"]*)">|<option value="[^"]*"[^>]*>([^<]*)</option>`).FindAllStringSubmatch(picker, -1)
	var got []string
	for _, g := range groups {
		got = append(got, g[1]+g[2])
	}
	sameLines(t, "the vehicle picker", got, []string{
		"Choose…", "Dee Rowan", "Ford F-150", "Marcus Bell", "2014 Honda Accord", "2008 Toyota Tacoma", "+ New vehicle…",
	})
	if pickedVehicle(t, p) != "" {
		t.Errorf("the picker starts on a vehicle")
	}

	p = logJobOnAllJobs(t, b, idOf(accordPage), job{date: "2026-11-03", services: []string{"Oil change"}, spent: "12.50", charged: "45"})
	if p.Path != "/vehicles" || p.Status != 200 {
		t.Fatalf("saving on All jobs ended on %s with status %d, want /vehicles", p.Path, p.Status)
	}
	p.Shows(t, "Saved job 1001 on the 2014 Honda Accord: Oil change.")
	// The date stays as he set it, and the picker is ready for the next
	// vehicle.
	if !strings.Contains(p.Body, `name="date" value="2026-11-03"`) {
		t.Errorf("after a save on All jobs the date is not the one he set, 2026-11-03")
	}
	if got := pickedVehicle(t, p); got != "" {
		t.Errorf("after a save the picker still shows %s", got)
	}
	if !strings.Contains(p.Body, `<tr class="new" data-find="2014 Honda Accord`) {
		t.Errorf("the saved job is not highlighted")
	}

	p = logJobOnAllJobs(t, b, idOf(f150Page), job{date: "2026-11-03", services: []string{"Wiper blades"}, charged: "35"})
	p.Shows(t, "Saved job 1002 on the Ford F-150: Wiper blades.")
	sameLines(t, "the list on All jobs", allJobsRows(t, p), []string{
		"November 2026 · 2 jobs | $12.50 | $80.00 | +$67.50",
		"Nov 3 | Ford F-150 · Dee Rowan | Wiper blades | $0.00 | $35.00 | +$35.00",
		"Nov 3 | 2014 Honda Accord · Marcus Bell | Oil change | $12.50 | $45.00 | +$32.50",
	})
	// Each job is on its own vehicle's page too.
	if rows := jobRows(t, b.Get(f150Page)); len(rows) != 1 || rows[0].work != "Wiper blades" {
		t.Errorf("the F-150's page lists %v", rows)
	}
}

func TestAllJobsRefusesAJobWithNoVehiclePicked(t *testing.T) {
	for _, picked := range []string{"", "new", "99"} {
		t.Run("vehicle "+picked, func(t *testing.T) {
			_, b := setUp(t)
			addVehicle(t, b, accord)
			j := job{date: "2026-11-03", services: []string{"Oil change"}, odometer: "84250", spent: "12.50", charged: "45", note: "Check the belt"}
			p := logJobOnAllJobs(t, b, picked, j)
			if p.Status != 422 || p.Path != "/jobs" {
				t.Fatalf("ended on %s with status %d, want the form again with 422", p.Path, p.Status)
			}
			p.Shows(t, "Pick the vehicle the job was on.")
			// The cursor waits in the picker, which shows no vehicle.
			if got := pickedVehicle(t, p); got != "" {
				t.Errorf("the picker shows %q", got)
			}
			if !strings.Contains(p.Body, `<select name="vehicle" id="vehicle" autofocus>`) {
				t.Errorf("the cursor is not in the picker")
			}
			for _, typed := range []string{j.date, j.odometer, j.spent, j.charged, j.note, "Oil change"} {
				if !strings.Contains(p.Body, `value="`+typed+`"`) {
					t.Errorf("the form lost %q", typed)
				}
			}
			if rows := allJobsRows(t, b.Get("/vehicles")); rows != nil {
				t.Errorf("the refused job was saved: %v", rows)
			}
		})
	}
}

func TestARefusedJobOnAllJobsKeepsThePickedVehicle(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	tacomaPage := addVehicle(t, b, tacoma).Path
	p := logJobOnAllJobs(t, b, idOf(tacomaPage), job{date: "2026-11-03"})
	p.Shows(t, "The job needs at least one service.")
	if got := pickedVehicle(t, p); got != "2008 Toyota Tacoma" {
		t.Errorf("the refused form picks %q, want the 2008 Toyota Tacoma", got)
	}
}

// formDate is the date the job form on p starts on.
func formDate(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := regexp.MustCompile(`name="date" value="([^"]*)"`).FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no date on its job form", p.Path)
	}
	return m[1]
}

func TestTheDateHeSavedWithFollowsHimToEveryJobFormThatDay(t *testing.T) {
	a, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	pages := []string{accordPage, f150Page, "/vehicles"}
	dates := func(want string) {
		t.Helper()
		for _, path := range pages {
			if got := formDate(t, b.Get(path)); got != want {
				t.Errorf("the job form on %s starts on %s, want %s", path, got, want)
			}
		}
	}
	dates("2026-11-21")

	logJob(t, b, accordPage, job{date: "2026-11-03", services: []string{"Oil change"}})
	dates("2026-11-03")
	logJobOnAllJobs(t, b, idOf(f150Page), job{date: "2026-10-30", services: []string{"Battery"}})
	dates("2026-10-30")
	// A refused job changes nothing.
	logJob(t, b, f150Page, job{date: "2026-01-01"})
	logJobOnAllJobs(t, b, "", job{date: "2026-01-02", services: []string{"Battery"}})
	dates("2026-10-30")

	// Another browser starts on today.
	other := a.Browser()
	other.SignIn(password)
	if got := formDate(t, other.Get(accordPage)); got != "2026-11-21" {
		t.Errorf("another browser starts on %s, want 2026-11-21", got)
	}
	// The next day by the app's clock every form starts on that day.
	a.Clock.Advance(24 * time.Hour)
	dates("2026-11-22")
}

func TestANewVehicleFromThePickerComesBackPickedOnAllJobs(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)

	// "+ New vehicle…" in the picker opens this form.
	form := b.Get("/vehicles/new?for=all-jobs")
	form.Shows(t, "New vehicle", "Save vehicle")
	if !strings.Contains(form.Body, `<a class="btn" href="/vehicles">Cancel</a>`) {
		t.Errorf("Cancel on the new vehicle form does not lead back to All jobs")
	}

	// A mistake keeps him on the way back to All jobs.
	refused := f150.form()
	refused.Set("make", "")
	refused.Set("for", "all-jobs")
	p := b.Post("/vehicles", refused)
	p.Shows(t, "The vehicle needs a make.")
	if !strings.Contains(p.Body, `name="for" value="all-jobs"`) {
		t.Fatalf("the refused vehicle form forgets it came from All jobs")
	}

	saved := f150.form()
	saved.Set("for", "all-jobs")
	p = b.Post("/vehicles", saved)
	if p.Path != "/vehicles" || p.Status != 200 {
		t.Fatalf("saving the vehicle ended on %s with status %d, want All jobs", p.Path, p.Status)
	}
	if got := pickedVehicle(t, p); got != "Ford F-150" {
		t.Errorf("back on All jobs the picker shows %q, want the new Ford F-150", got)
	}
	if !regexp.MustCompile(`<input id="service"[^>]*autofocus>`).MatchString(p.Body) {
		t.Errorf("the cursor is not in the services box, ready for the first job")
	}

	id := regexp.MustCompile(`<option value="(\d+)" selected>`).FindStringSubmatch(p.Body)[1]
	p = logJobOnAllJobs(t, b, id, job{date: "2026-11-21", services: []string{"Battery"}, spent: "150", charged: "180"})
	p.Shows(t, "Saved job 1001 on the Ford F-150: Battery.")

	// From "+ New vehicle" under the list, saving still opens the vehicle.
	if p := addVehicle(t, b, tacoma); !regexp.MustCompile(`^/vehicles/\d+$`).MatchString(p.Path) {
		t.Errorf("saving a vehicle from the list ended on %s, want its page", p.Path)
	}
}
