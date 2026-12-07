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

// job is the job form as the mechanic fills it in. services are in the order
// he added them.
type job struct {
	date, odometer, spent, charged, note string
	services                             []string
}

func (j job) form() url.Values {
	return url.Values{
		"date": {j.date}, "odometer": {j.odometer}, "spent": {j.spent},
		"charged": {j.charged}, "note": {j.note}, "service": j.services,
	}
}

// logJob fills in the job form on the vehicle page at vehiclePath and saves
// it.
func logJob(t *testing.T, b *apptest.Browser, vehiclePath string, j job) apptest.Page {
	t.Helper()
	return b.Post(vehiclePath+"/jobs", j.form())
}

// jobRow is one row of a vehicle's job list, as the mechanic reads it.
type jobRow struct {
	date, work, odometer, spent, charged, profit string
	// new is true for the row the page highlights as just saved.
	new bool
}

var (
	jobList = regexp.MustCompile(`(?s)<table class="jobs">.*?<tbody>(.*?)</tbody>`)
	jobTR   = regexp.MustCompile(`(?s)<tr( class="new")?>(.*?)</tr>`)
	// The cell with "Edit" and "Delete" has class "acts", and the "Parts
	// receipts" cell has class "rcs". Both are skipped.
	jobTD = regexp.MustCompile(`(?s)<td(?: class="([^"]*)")?[^>]*>(.*?)</td>`)
)

// jobRows reads the vehicle's job list, top row first.
func jobRows(t *testing.T, p apptest.Page) []jobRow {
	t.Helper()
	list := jobList.FindStringSubmatch(p.Body)
	if list == nil {
		return nil
	}
	text := func(s string) string {
		return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(s, " "))), " ")
	}
	var rows []jobRow
	for _, tr := range jobTR.FindAllStringSubmatch(list[1], -1) {
		var cells []string
		for _, td := range jobTD.FindAllStringSubmatch(tr[2], -1) {
			if !strings.Contains(td[1], "acts") && !strings.Contains(td[1], "rcs") {
				cells = append(cells, text(td[2]))
			}
		}
		if len(cells) != 6 {
			t.Fatalf("a job row has %d cells, want 6: %q", len(cells), cells)
		}
		rows = append(rows, jobRow{cells[0], cells[1], cells[2], cells[3], cells[4], cells[5], tr[1] != ""})
	}
	return rows
}

// vehicleWithJobs sets up the app, adds the Accord and returns the browser
// and the Accord's page.
func vehicleWithJobs(t *testing.T) (*apptest.Browser, string) {
	t.Helper()
	_, b := setUp(t)
	return b, addVehicle(t, b, accord).Path
}

func TestALoggedJobIsListedOnItsVehicle(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	b.Get(accordPage).Shows(t, "Nothing logged for this vehicle yet.", "Add job")

	p := logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, odometer: "84250", spent: "41.37", charged: "95", note: "Drain plug was loose"})
	if p.Status != http.StatusOK || p.Path != accordPage {
		t.Fatalf("saving the job ended on %s with status %d, want %s", p.Path, p.Status, accordPage)
	}
	want := []jobRow{{"Nov 18, 2026", "Oil change Drain plug was loose", "84,250", "$41.37", "$95.00", "+$53.63", true}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("the job list is %v, want %v", got, want)
	}
	p.Shows(t, "Saved job 1001: Oil change.")
}

func sameRows(got, want []jobRow) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestJobsAreNumberedFrom1001AndListedNewestFirst(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-10-02", services: []string{"Oil change"}, odometer: "81900", spent: "30", charged: "70"})
	// Logged later for an earlier date, so it goes below.
	p := logJob(t, b, accordPage, job{date: "2026-03-15", services: []string{"Brake pads"}, odometer: "84,100", spent: "1,200", charged: "1100"})
	p.Shows(t, "Saved job 1002: Brake pads.")
	// Two jobs on one date: the one saved last goes on top. A blank odometer
	// stays blank.
	p = logJob(t, b, accordPage, job{date: "2026-10-02", services: []string{"Wiper blades"}})
	p.Shows(t, "Saved job 1003: Wiper blades.")

	want := []jobRow{
		{"Oct 2, 2026", "Wiper blades", "", "$0.00", "$0.00", "$0.00", true},
		{"Oct 2, 2026", "Oil change", "81,900", "$30.00", "$70.00", "+$40.00", false},
		{"Mar 15, 2026", "Brake pads", "84,100", "$1,200.00", "$1,100.00", "−$100.00", false},
	}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("the job list is\n%v\nwant\n%v", got, want)
	}
	// The latest odometer is the highest reading, which here is on the
	// oldest job.
	p.Shows(t, "Marcus Bell · KLM-4821 · 84,100 mi", "Charged $1,170.00 · Spent $1,230.00 · Profit −$60.00")
	if !strings.Contains(p.Body, `placeholder="84,100"`) {
		t.Errorf("the odometer field does not show 84,100 as a hint")
	}

	// A fresh visit highlights nothing and names no job.
	p = b.Get(accordPage)
	p.Lacks(t, "Saved job")
	for _, r := range jobRows(t, p) {
		if r.new {
			t.Errorf("a fresh visit highlights %v", r)
		}
	}
	// Another vehicle has none of these jobs.
	other := addVehicle(t, b, f150)
	other.Shows(t, "Nothing logged for this vehicle yet.", "Charged $0.00 · Spent $0.00 · Profit $0.00")
	other.Lacks(t, "Dee Rowan ·")
}

func TestTheDateStartsAsTodayAndStaysAsSetAfterASave(t *testing.T) {
	a, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	if p := b.Get(accordPage); !strings.Contains(p.Body, `name="date" value="2026-11-21"`) {
		t.Errorf("the date does not start as the app's today, 2026-11-21")
	}
	p := logJob(t, b, accordPage, job{date: "2026-11-03", services: []string{"Oil change"}})
	if !strings.Contains(p.Body, `name="date" value="2026-11-03"`) {
		t.Errorf("after a save the date is not the one he set, 2026-11-03")
	}
	// The next day by the app's clock, a fresh visit starts on that day.
	a.Clock.Advance(24 * time.Hour)
	if p := b.Get(accordPage); !strings.Contains(p.Body, `name="date" value="2026-11-22"`) {
		t.Errorf("a day later the date does not start as 2026-11-22")
	}
}

// priceList reads the services the job form picks from, with the amounts
// picking one fills in: name, then spent and charged.
func priceList(t *testing.T, p apptest.Page) []string {
	t.Helper()
	list := regexp.MustCompile(`(?s)<datalist id="services">(.*?)</datalist>`).FindStringSubmatch(p.Body)
	if list == nil {
		t.Fatalf("the job form has no list of services")
	}
	var got []string
	for _, m := range regexp.MustCompile(`<option value="([^"]*)" data-spent="([^"]*)" data-charged="([^"]*)">`).FindAllStringSubmatch(list[1], -1) {
		got = append(got, html.UnescapeString(m[1])+" "+m[2]+" "+m[3])
	}
	return got
}

func TestSavingAJobAddsItsNewServicesToThePriceList(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	if got := priceList(t, b.Get(accordPage)); len(got) != 0 {
		t.Fatalf("the price list starts with %v", got)
	}

	// Alone on its job, a new service takes the job's amounts.
	logJob(t, b, accordPage, job{date: "2026-11-20", services: []string{"Oil change"}, spent: "12.50", charged: "45"})
	// With other services, a new one starts at zero, and one already on the
	// list keeps its amounts, whatever capitals he typed it with.
	p := logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Tire rotation", "oil CHANGE", "Cabin filter"}, spent: "30", charged: "90"})

	want := "Cabin filter 0.00 0.00|Oil change 12.50 45.00|Tire rotation 0.00 0.00"
	if got := strings.Join(priceList(t, p), "|"); got != want {
		t.Errorf("the price list is %q, want %q", got, want)
	}
	// The job keeps its services in the order he added them, under the
	// names on the price list.
	if got := jobRows(t, p)[0].work; got != "Tire rotation, Oil change, Cabin filter" {
		t.Errorf("the job's work reads %q", got)
	}
	// A known service alone on a job keeps its amounts too.
	p = logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Tire rotation"}, spent: "5", charged: "25"})
	if got := strings.Join(priceList(t, p), "|"); got != want {
		t.Errorf("after a job with only a known service the price list is %q, want %q", got, want)
	}
}

func TestAmountsAreReadAsDollarsAndCents(t *testing.T) {
	for _, tc := range []struct {
		typed, shown string
	}{
		{"95", "$95.00"},
		{"41.37", "$41.37"},
		{"41.5", "$41.50"},
		{"12.", "$12.00"},
		{"$1,234.56", "$1,234.56"},
		{"1,234,567", "$1,234,567.00"},
		{" $ 7 ", "$7.00"},
		{"", "$0.00"},
		{"0", "$0.00"},
	} {
		t.Run("typed "+tc.typed, func(t *testing.T) {
			b, accordPage := vehicleWithJobs(t)
			p := logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Inspection"}, spent: tc.typed, charged: tc.typed})
			if p.Status != http.StatusOK {
				t.Fatalf("saving %q got status %d: %s", tc.typed, p.Status, p.Text())
			}
			if r := jobRows(t, p); len(r) != 1 || r[0].spent != tc.shown || r[0].charged != tc.shown {
				t.Errorf("%q is listed as %v, want %s", tc.typed, r, tc.shown)
			}
		})
	}
}

func TestTheAppRefusesAMistakeOnTheJobFormAndSaysWhy(t *testing.T) {
	ok := job{date: "2026-11-03", services: []string{"Oil change", "Tire rotation"}, odometer: "84250", spent: "12.50", charged: "45", note: "Check the belt"}
	for _, tc := range []struct {
		name    string
		change  func(*job)
		message string
	}{
		{"no service", func(j *job) { j.services = nil }, "The job needs at least one service."},
		{"a blank service", func(j *job) { j.services = []string{"  "} }, "The job needs at least one service."},
		{"a negative amount", func(j *job) { j.spent = "-5" }, "The amount spent can't be negative."},
		{"a negative amount with a dollar sign", func(j *job) { j.charged = "$-5.00" }, "The amount charged can't be negative."},
		{"three decimals", func(j *job) { j.charged = "45.005" }, "The amount charged can have at most two decimals, like 41.37."},
		{"a comma where a decimal point goes", func(j *job) { j.spent = "12,50" }, "The amount spent has a comma in the wrong place. Use commas only between thousands, like 1,234.50."},
		{"a comma after the decimal point", func(j *job) { j.charged = "1.234,5" }, "The amount charged has a comma in the wrong place. Use commas only between thousands, like 1,234.50."},
		{"words for an amount", func(j *job) { j.spent = "twelve" }, "Type the amount spent in dollars, like 41.37, or leave it blank."},
		{"an odometer that is not a number", func(j *job) { j.odometer = "84k" }, "Type the odometer as a whole number, like 84250, or leave it blank."},
		{"no date", func(j *job) { j.date = "" }, "Type the date as year, month and day, like 2026-11-21."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, accordPage := vehicleWithJobs(t)
			j := ok
			tc.change(&j)
			p := logJob(t, b, accordPage, j)
			if p.Status != http.StatusUnprocessableEntity || p.Path != accordPage+"/jobs" {
				t.Fatalf("ended on %s with status %d, want the form again with 422", p.Path, p.Status)
			}
			p.Shows(t, tc.message)
			// The form keeps what he typed.
			for _, typed := range append([]string{j.date, j.odometer, j.spent, j.charged, j.note}, j.services...) {
				if strings.TrimSpace(typed) != "" && !strings.Contains(p.Body, `value="`+html.EscapeString(typed)+`"`) {
					t.Errorf("the form lost %q", typed)
				}
			}
			p = b.Get(accordPage)
			p.Shows(t, "Nothing logged for this vehicle yet.")
			if got := priceList(t, p); len(got) != 0 {
				t.Errorf("the refused job added %v to the price list", got)
			}
		})
	}
}

func TestAJobOnAVehicleThatDoesNotExistIsNotFound(t *testing.T) {
	_, b := setUp(t)
	if p := logJob(t, b, "/vehicles/7", job{date: "2026-11-21", services: []string{"Oil change"}}); p.Status != http.StatusNotFound {
		t.Errorf("logging a job on a vehicle that does not exist got status %d, want 404", p.Status)
	}
}

func TestARefusedJobKeepsWhichAmountsHeTypedIn(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	form := job{date: "2026-11-21", spent: "12.50", charged: "45"}.form()
	form.Set("charged_typed", "1")
	p := b.Post(accordPage+"/jobs", form)
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("a job with no service got status %d, want 422", p.Status)
	}
	// The browser stops filling in an amount once he has typed in it, and
	// the form must still say so when it comes back.
	if !strings.Contains(p.Body, `name="charged_typed" value="1"`) || !strings.Contains(p.Body, `name="spent_typed" value=""`) {
		t.Errorf("the form lost which amounts he typed in")
	}
}
