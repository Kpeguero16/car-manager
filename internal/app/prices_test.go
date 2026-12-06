package app_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// service is the Prices tab's row for one service, as the mechanic fills it
// in: its name, what he charges and what the parts usually cost.
type service struct{ name, charges, parts string }

func (s service) form() url.Values {
	return url.Values{"name": {s.name}, "charges": {s.charges}, "parts": {s.parts}}
}

// addService fills in the new-service row on the Prices tab and presses
// "Add".
func addService(t *testing.T, b *apptest.Browser, s service) apptest.Page {
	t.Helper()
	return b.Post("/prices", s.form())
}

var (
	priceTable = regexp.MustCompile(`(?s)<table class="prices">.*?<thead>(.*?)</thead>.*?<tbody>(.*?)</tbody>`)
	priceTR    = regexp.MustCompile(`(?s)<tr( class="new")?>(.*?)</tr>`)
	priceTD    = regexp.MustCompile(`(?s)<t[dh][^>]*>(.*?)</t[dh]>`)
	inputValue = regexp.MustCompile(`<input[^>]*\bvalue="([^"]*)"`)
	actionOf   = regexp.MustCompile(`<form[^>]*\bid="([^"]*)"[^>]*\baction="([^"]*)"`)
)

// priceCell reads one cell as the mechanic sees it: the value of the field
// in it, or else its text.
func priceCell(td string) string {
	if m := inputValue.FindStringSubmatch(td); m != nil {
		return html.UnescapeString(m[1])
	}
	return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(td, " "))), " ")
}

// prices reads the Prices tab's table: the headings, then one line per
// service with its name, what he charges, what the parts cost, the profit
// and, when the row has one, the reminder. The new-service row at the bottom
// is left out.
func prices(t *testing.T, p apptest.Page) (headings string, rows []string) {
	t.Helper()
	m := priceTable.FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no price list. It shows:\n%s", p.Path, p.Text())
	}
	var heads []string
	for _, th := range priceTD.FindAllStringSubmatch(m[1], -1) {
		if h := priceCell(th[1]); h != "" {
			heads = append(heads, h)
		}
	}
	for _, tr := range priceTR.FindAllStringSubmatch(m[2], -1) {
		if strings.Contains(tr[2], `form="new-service"`) {
			continue
		}
		var cells []string
		for _, td := range priceTD.FindAllStringSubmatch(tr[2], -1) {
			cells = append(cells, priceCell(td[1]))
		}
		line := strings.Join([]string{cells[0], cells[1], cells[2], cells[4]}, " | ")
		if cells[3] != "" {
			line += " | " + cells[3]
		}
		rows = append(rows, line)
	}
	return strings.Join(heads, " | "), rows
}

// servicePath returns the address the named service's row saves to.
func servicePath(t *testing.T, p apptest.Page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<tr[^>]*>\s*<td><input[^>]*form="([^"]*)"[^>]*value="` + regexp.QuoteMeta(html.EscapeString(name)) + `"`).FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("the price list has no row for %q", name)
	}
	for _, f := range actionOf.FindAllStringSubmatch(p.Body, -1) {
		if f[1] == m[1] {
			return f[2]
		}
	}
	t.Fatalf("the row for %q has no form", name)
	return ""
}

func TestAFreshAppHasAnEmptyPriceList(t *testing.T) {
	_, b := setUp(t)
	p := b.Get("/prices")
	p.Shows(t, "Your price list is empty.")
	heads, rows := prices(t, p)
	if heads != "Service | I charge ($) | Parts usually cost ($) | Remind after (months) | Profit" {
		t.Errorf("the headings are %q", heads)
	}
	if len(rows) != 0 {
		t.Errorf("a fresh app's price list has %v", rows)
	}
}

func TestTheMechanicAddsAServiceOnThePricesTab(t *testing.T) {
	_, b := setUp(t)
	p := addService(t, b, service{"Oil change", "85", "$38.50"})
	if p.Status != http.StatusOK || p.Path != "/prices" {
		t.Fatalf("adding a service ended on %s with status %d", p.Path, p.Status)
	}
	addService(t, b, service{"  Brake   pads ", "220", ""})
	p = addService(t, b, service{"Diagnostic", "", "70"})
	_, rows := prices(t, p)
	want := "Brake pads | 220.00 | 0.00 | +$220.00\nDiagnostic | 0.00 | 70.00 | −$70.00\nOil change | 85.00 | 38.50 | +$46.50"
	if got := strings.Join(rows, "\n"); got != want {
		t.Errorf("the price list is\n%s\nwant\n%s", got, want)
	}
	p.Shows(t, "Added Diagnostic.")
	// The job form picks from the same list.
	accordPage := addVehicle(t, b, accord).Path
	if got := strings.Join(priceList(t, b.Get(accordPage)), "|"); got != "Brake pads 0.00 220.00|Diagnostic 70.00 0.00|Oil change 38.50 85.00" {
		t.Errorf("the job form picks from %q", got)
	}
}

func TestTheAppRefusesAMistakeOnThePricesTabAndSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		s       service
		message string
	}{
		{"no name", service{"  ", "85", "38"}, "The service needs a name."},
		{"a negative amount", service{"Oil change", "-5", "38"}, "The amount you charge can't be negative."},
		{"three decimals", service{"Oil change", "85", "38.005"}, "The amount the parts usually cost can have at most two decimals, like 41.37."},
		{"words for an amount", service{"Oil change", "lots", ""}, "Type the amount you charge in dollars, like 41.37, or leave it blank."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, b := setUp(t)
			p := addService(t, b, tc.s)
			if p.Status != http.StatusUnprocessableEntity || p.Path != "/prices" {
				t.Fatalf("ended on %s with status %d, want the tab again with 422", p.Path, p.Status)
			}
			p.Shows(t, tc.message)
			// The new-service row keeps what he typed.
			for _, typed := range []string{tc.s.name, tc.s.charges, tc.s.parts} {
				if !strings.Contains(p.Body, `value="`+html.EscapeString(typed)+`"`) {
					t.Errorf("the form lost %q", typed)
				}
			}
			if _, rows := prices(t, p); len(rows) != 0 {
				t.Errorf("the refused service was saved: %v", rows)
			}
		})
	}
}

func TestAChangedAmountAppliesToTheNextJobAndLeavesSavedJobsAlone(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-20", services: []string{"Oil change"}, spent: "38", charged: "85"})

	p := b.Post(servicePath(t, b.Get("/prices"), "Oil change"), service{"Oil change", "95.50", "40"}.form())
	if p.Status != http.StatusOK || p.Path != "/prices" {
		t.Fatalf("saving the row ended on %s with status %d", p.Path, p.Status)
	}
	p.Shows(t, "Saved Oil change.")
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Oil change | 95.50 | 40.00 | +$55.50" {
		t.Errorf("the price list is %v", rows)
	}

	p = b.Get(accordPage)
	if got := strings.Join(priceList(t, p), "|"); got != "Oil change 40.00 95.50" {
		t.Errorf("the next job picks from %q", got)
	}
	want := []jobRow{{"Nov 20, 2026", "Oil change", "", "$38.00", "$85.00", "+$47.00", false}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("the saved job is %v, want %v", got, want)
	}
}

func TestARenamedServiceShowsItsNewNameOnEveryJobThatHasIt(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-01", services: []string{"Tire rotation", "Oil change"}, spent: "38", charged: "85"})
	logJob(t, b, f150Page, job{date: "2026-11-02", services: []string{"Oil change"}, spent: "40", charged: "90"})

	p := b.Post(servicePath(t, b.Get("/prices"), "Oil change"), service{"Synthetic oil change", "90", "40"}.form())
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Synthetic oil change | 90.00 | 40.00 | +$50.00\nTire rotation | 0.00 | 0.00 | $0.00" {
		t.Errorf("the price list is %v", rows)
	}
	if got := jobRows(t, b.Get(accordPage))[0].work; got != "Tire rotation, Synthetic oil change" {
		t.Errorf("the Accord's job reads %q", got)
	}
	if got := jobRows(t, b.Get(f150Page))[0].work; got != "Synthetic oil change" {
		t.Errorf("the F-150's job reads %q", got)
	}
	// A change of capital letters alone is a rename too.
	p = b.Post(servicePath(t, b.Get("/prices"), "Tire rotation"), service{"tire Rotation", "30", "0"}.form())
	if p.Status != http.StatusOK {
		t.Fatalf("renaming to other capitals got status %d: %s", p.Status, p.Text())
	}
	if got := jobRows(t, b.Get(accordPage))[0].work; got != "tire Rotation, Synthetic oil change" {
		t.Errorf("the Accord's job reads %q", got)
	}
}

func TestTheAppRefusesASecondServiceWithTheSameName(t *testing.T) {
	_, b := setUp(t)
	addService(t, b, service{"Oil change", "85", "38"})
	addService(t, b, service{"Tire rotation", "30", "0"})

	p := addService(t, b, service{"OIL  change ", "99", "1"})
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("adding a second Oil change got status %d", p.Status)
	}
	p.Shows(t, "Oil change is already on the price list.")

	// Renaming one service to another's name is refused too, and the row
	// keeps what he typed.
	p = b.Post(servicePath(t, b.Get("/prices"), "Tire rotation"), service{"oil change", "31", "2"}.form())
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("renaming to Oil change got status %d", p.Status)
	}
	p.Shows(t, "Oil change is already on the price list.")
	_, rows := prices(t, p)
	if got := strings.Join(rows, "\n"); got != "Oil change | 85.00 | 38.00 | +$47.00\noil change | 31 | 2 | " {
		t.Errorf("after the refusals the tab shows\n%s", got)
	}
	_, rows = prices(t, b.Get("/prices"))
	if got := strings.Join(rows, "\n"); got != "Oil change | 85.00 | 38.00 | +$47.00\nTire rotation | 30.00 | 0.00 | +$30.00" {
		t.Errorf("after the refusals the price list is\n%s", got)
	}
}

func TestAServiceThatDoesNotExistIsNotFound(t *testing.T) {
	_, b := setUp(t)
	for _, path := range []string{"/prices/1", "/prices/1/remove", "/prices/x", "/prices/x/remove"} {
		if p := b.Post(path, service{"Oil change", "1", "1"}.form()); p.Status != http.StatusNotFound {
			t.Errorf("POST %s got status %d, want 404", path, p.Status)
		}
	}
	if _, rows := prices(t, b.Get("/prices")); len(rows) != 0 {
		t.Errorf("the price list is %v", rows)
	}
}

// removeService presses "Remove" on the named service's row.
func removeService(t *testing.T, b *apptest.Browser, name string) apptest.Page {
	t.Helper()
	return b.Post(servicePath(t, b.Get("/prices"), name)+"/remove", nil)
}

func TestRemoveDeletesAServiceThatNoJobUses(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	addService(t, b, service{"Oil change", "85", "38"})
	addService(t, b, service{"Tire rotation", "30", "0"})

	p := removeService(t, b, "Oil change")
	if p.Status != http.StatusOK || p.Path != "/prices" {
		t.Fatalf("Remove ended on %s with status %d", p.Path, p.Status)
	}
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Tire rotation | 30.00 | 0.00 | +$30.00" {
		t.Errorf("the price list is %v", rows)
	}
	if got := strings.Join(priceList(t, b.Get(accordPage)), "|"); got != "Tire rotation 0.00 30.00" {
		t.Errorf("the job form picks from %q", got)
	}
	// It is gone, so adding it again starts afresh.
	p = addService(t, b, service{"oil change", "90", "40"})
	p.Shows(t, "Added oil change.")
	if _, rows := prices(t, p); rows[0] != "oil change | 90.00 | 40.00 | +$50.00" {
		t.Errorf("the price list is %v", rows)
	}
}

func TestRemoveHidesAServiceThatJobsUseAndTheyKeepShowingIt(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-20", services: []string{"Oil change", "Tire rotation"}, spent: "38", charged: "85"})

	oilChange := servicePath(t, b.Get("/prices"), "Oil change")
	p := removeService(t, b, "Oil change")
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Tire rotation | 0.00 | 0.00 | $0.00" {
		t.Errorf("the price list is %v", rows)
	}
	p = b.Get(accordPage)
	if got := strings.Join(priceList(t, p), "|"); got != "Tire rotation 0.00 0.00" {
		t.Errorf("the job form picks from %q", got)
	}
	want := []jobRow{{"Nov 20, 2026", "Oil change, Tire rotation", "", "$38.00", "$85.00", "+$47.00", false}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("the job is %v, want %v", got, want)
	}
	// A hidden service can't be changed or removed again.
	for _, path := range []string{oilChange, oilChange + "/remove"} {
		if p := b.Post(path, service{"Oil change", "1", "1"}.form()); p.Status != http.StatusNotFound {
			t.Errorf("POST %s on the hidden service got status %d, want 404", path, p.Status)
		}
	}
}

// hiddenOilChange logs a job with Oil change at $85.00 and $38.00, then
// removes it from the price list.
func hiddenOilChange(t *testing.T) (*apptest.Browser, string) {
	t.Helper()
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-20", services: []string{"Oil change"}, spent: "38", charged: "85"})
	removeService(t, b, "Oil change")
	return b, accordPage
}

func TestTypingAHiddenServicesNameOnThePricesTabBringsItBack(t *testing.T) {
	b, accordPage := hiddenOilChange(t)
	p := addService(t, b, service{"OIL CHANGE", "120", "60"})
	if p.Status != http.StatusOK || p.Path != "/prices" {
		t.Fatalf("adding it again ended on %s with status %d", p.Path, p.Status)
	}
	p.Shows(t, "Oil change is back on the price list with its old amounts.")
	if _, rows := prices(t, p); strings.Join(rows, "\n") != "Oil change | 85.00 | 38.00 | +$47.00" {
		t.Errorf("the price list is %v", rows)
	}
	// It is the same service: renaming it renames the old job.
	b.Post(servicePath(t, p, "Oil change"), service{"Oil and filter", "85", "38"}.form())
	if got := jobRows(t, b.Get(accordPage))[0].work; got != "Oil and filter" {
		t.Errorf("the old job reads %q", got)
	}
}

func TestTypingAHiddenServicesNameOnAJobBringsItBack(t *testing.T) {
	b, accordPage := hiddenOilChange(t)
	// Alone on a job, a new service would take the job's amounts. This one
	// keeps its old ones.
	p := logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"oil change"}, spent: "1", charged: "2"})
	if got := strings.Join(priceList(t, p), "|"); got != "Oil change 38.00 85.00" {
		t.Errorf("the job form picks from %q", got)
	}
	_, rows := prices(t, b.Get("/prices"))
	if got := strings.Join(rows, "\n"); got != "Oil change | 85.00 | 38.00 | +$47.00" {
		t.Errorf("the price list is\n%s", got)
	}
	// It is the same service on both jobs.
	b.Post(servicePath(t, b.Get("/prices"), "Oil change"), service{"Oil and filter", "85", "38"}.form())
	for _, r := range jobRows(t, b.Get(accordPage)) {
		if r.work != "Oil and filter" {
			t.Errorf("a job reads %q", r.work)
		}
	}
}

func TestRenamingAServiceToAHiddenOnesNameIsRefused(t *testing.T) {
	b, _ := hiddenOilChange(t)
	addService(t, b, service{"Tire rotation", "30", "0"})
	p := b.Post(servicePath(t, b.Get("/prices"), "Tire rotation"), service{"oil change", "30", "0"}.form())
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want 422", p.Status)
	}
	p.Shows(t, "You removed a service called Oil change. Add it as a new service to bring it back.")
}
