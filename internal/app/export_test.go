package app_test

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

var (
	exportPicker = regexp.MustCompile(`(?s)<label[^>]*>\s*Vehicle\s*<select name="vehicle"[^>]*>(.*?)</select>`)
	pickerItem   = regexp.MustCompile(`(?s)<optgroup label="([^"]*)">|<option value="(\d+)"( selected)?>(.*?)</option>`)
)

// exportVehicles reads the Export tab's "Vehicle" picker as the mechanic
// sees it: each customer and their vehicles, with a star on the picked one.
// Customers are joined by " | ".
func exportVehicles(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := exportPicker.FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no picker labelled \"Vehicle\"", p.Path)
	}
	var groups []group
	for _, item := range pickerItem.FindAllStringSubmatch(m[1], -1) {
		if item[1] != "" {
			groups = append(groups, group{customer: text(item[1])})
			continue
		}
		name := text(item[4])
		if item[3] != "" {
			name += " *"
		}
		g := &groups[len(groups)-1]
		g.vehicles = append(g.vehicles, name)
	}
	var read []string
	for _, g := range groups {
		read = append(read, g.customer+": "+strings.Join(g.vehicles, ", "))
	}
	return strings.Join(read, " | ")
}

func TestTheExportTabPicksAVehicleByCustomerArchivedIncluded(t *testing.T) {
	_, b := setUp(t)
	p := b.Get("/export")
	p.Shows(t, "No vehicles yet. Add one with + New vehicle")
	p.Lacks(t, "Print / Save PDF")
	if !strings.Contains(p.Body, `<a href="/vehicles/new">+ New vehicle</a>`) {
		t.Errorf("with no vehicles the Export tab has no link to + New vehicle")
	}

	addVehicle(t, b, accord)
	tacomaPage := addVehicle(t, b, tacoma).Path
	archive(t, b, addVehicle(t, b, f150).Path)

	// With no vehicle in the address the tab opens on the first vehicle he
	// still sees. The archived F-150 comes first, under Dee Rowan.
	p = b.Get("/export")
	want := "Dee Rowan: Ford F-150 (archived) | Marcus Bell: 2014 Honda Accord *, 2008 Toyota Tacoma"
	if got := exportVehicles(t, p); got != want {
		t.Errorf("the picker reads %q, want %q", got, want)
	}
	p.Shows(t, "Service history", "My records", "Print / Save PDF")

	p = b.Get("/export?vehicle=" + idOf(tacomaPage))
	if got := exportVehicles(t, p); !strings.Contains(got, "2008 Toyota Tacoma *") {
		t.Errorf("/export?vehicle=%s picks %q, want the Tacoma", idOf(tacomaPage), got)
	}

	for _, bad := range []string{"999", "abc"} {
		if p := b.Follow("/export?vehicle=" + bad); p.Status != http.StatusNotFound {
			t.Errorf("/export?vehicle=%s got status %d, want 404", bad, p.Status)
		}
	}
}

var (
	sheet   = regexp.MustCompile(`(?s)<article class="sheet[^"]*"[^>]*>(.*?)</article>`)
	sheetTR = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	sheetTD = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
)

// sheetOf returns the printout's sheet on p, as HTML.
func sheetOf(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := sheet.FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no printout sheet", p.Path)
	}
	return m[1]
}

// sheetText is the printout's sheet as a reader sees it.
func sheetText(t *testing.T, p apptest.Page) string {
	t.Helper()
	return text(sheetOf(t, p))
}

// sheetRows reads the rows of the table on the printout, with the cells of
// each joined by " | ". Heading rows are left out.
func sheetRows(t *testing.T, p apptest.Page) []string {
	t.Helper()
	var rows []string
	for _, tr := range sheetTR.FindAllStringSubmatch(sheetOf(t, p), -1) {
		var cells []string
		for _, td := range sheetTD.FindAllStringSubmatch(tr[1], -1) {
			cells = append(cells, text(td[1]))
		}
		if cells != nil {
			rows = append(rows, strings.Join(cells, " | "))
		}
	}
	return rows
}

// note is a job's note with characters that HTML treats specially.
const note = `Said "squeal" & <grind> at 40 mph; rotors 'scored'`

// accordWithJobs adds the Accord and logs three jobs on it, out of date
// order. One has no odometer and the note above. Their spent amounts and
// profits appear nowhere else, so a printout that shows one is easy to catch.
func accordWithJobs(t *testing.T) (*apptest.App, *apptest.Browser, string) {
	t.Helper()
	a, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	for _, j := range []job{
		{date: "2026-03-30", services: []string{"Oil change"}, odometer: "86900", spent: "41.37", charged: "95", note: "Drain plug was loose"},
		{date: "2026-11-17", services: []string{"Brake pads", "Rotors"}, spent: "333.33", charged: "777.77", note: note},
		{date: "2026-07-08", services: []string{"Coolant flush"}, odometer: "91200", spent: "22.22", charged: "88.88"},
	} {
		if p := logJob(t, b, accordPage, j); p.Status != http.StatusOK {
			t.Fatalf("logging %v got status %d", j.services, p.Status)
		}
	}
	return a, b, accordPage
}

// showsNoSpentOrProfit fails the test if the sheet on p shows a spent amount
// or a profit from accordWithJobs, or the words for them.
func showsNoSpentOrProfit(t *testing.T, p apptest.Page) {
	t.Helper()
	got := sheetText(t, p)
	for _, secret := range []string{"Spent", "spent", "Profit", "profit", "41.37", "333.33", "22.22", "396.92", "53.63", "444.44", "66.66", "564.73"} {
		if strings.Contains(got, secret) {
			t.Errorf("the printout on %s shows %q:\n%s", p.Path, secret, got)
		}
	}
}

func TestTheServiceHistoryListsTheJobsOldestFirstWithNoMoney(t *testing.T) {
	a, b, accordPage := accordWithJobs(t)
	a.Clock.Advance(48 * time.Hour)

	p := b.Get("/export?vehicle=" + idOf(accordPage))
	got := sheetText(t, p)
	for _, w := range []string{
		"Service history 2014 Honda Accord",
		"Serviced by Main Street Garage", "Prepared Nov 23, 2026", "Odometer 91,200 mi",
		"Customer Marcus Bell", "Plate KLM-4821", "VIN 1HGCR2F3XEA104922",
		"Date Odometer Work performed",
		"3 jobs, Mar 2026 to Nov 2026.",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("the service history lacks %q:\n%s", w, got)
		}
	}
	sameLines(t, "the service history's jobs", sheetRows(t, p), []string{
		"Mar 30, 2026 | 86,900 | Oil change Drain plug was loose",
		"Jul 8, 2026 | 91,200 | Coolant flush",
		"Nov 17, 2026 | — | Brake pads, Rotors " + note,
	})
	showsNoSpentOrProfit(t, p)
	for _, word := range []string{"$", "Charged", "777.77", "Owner", "visit"} {
		if strings.Contains(got, word) {
			t.Errorf("the service history shows %q:\n%s", word, got)
		}
	}
	// The note prints as he typed it, and the page escapes it.
	if !strings.Contains(p.Body, `Said &#34;squeal&#34; &amp; &lt;grind&gt; at 40 mph; rotors &#39;scored&#39;`) {
		t.Errorf("the page does not hold the note escaped as typed")
	}
}

func TestAServiceHistoryLeavesOutWhatTheVehicleLacks(t *testing.T) {
	_, b := setUp(t)
	f150Page := addVehicle(t, b, f150).Path
	export := "/export?vehicle=" + idOf(f150Page)

	got := sheetText(t, b.Get(export))
	if !strings.Contains(got, "Customer Dee Rowan") || !strings.Contains(got, "No jobs yet.") {
		t.Errorf("the service history of a vehicle with no jobs reads:\n%s", got)
	}
	for _, missing := range []string{"Plate", "VIN", "Odometer", "Date"} {
		if strings.Contains(got, missing) {
			t.Errorf("the service history shows %q for a vehicle without one:\n%s", missing, got)
		}
	}

	logJob(t, b, f150Page, job{date: "2026-10-02", services: []string{"Inspection"}, charged: "60"})
	p := b.Get(export)
	sameLines(t, "the F-150's jobs", sheetRows(t, p), []string{"Oct 2, 2026 | — | Inspection"})
	if got := sheetText(t, p); !strings.HasSuffix(got, "1 job, Oct 2026.") || strings.Contains(got, " mi") {
		t.Errorf("with one job and no odometer the service history reads:\n%s", got)
	}

	logJob(t, b, f150Page, job{date: "2026-10-30", services: []string{"Battery"}})
	if got := sheetText(t, b.Get(export)); !strings.HasSuffix(got, "2 jobs, Oct 2026.") {
		t.Errorf("with two jobs in one month the service history reads:\n%s", got)
	}
}

func TestMyRecordsAddsSpentChargedAndProfitAndATotal(t *testing.T) {
	_, b, accordPage := accordWithJobs(t)

	p := b.Get("/export?vehicle=" + idOf(accordPage) + "&printout=my-records")
	if !strings.Contains(p.Body, `aria-pressed="true">My records`) {
		t.Errorf("the Export bar does not show My records as picked")
	}
	got := sheetText(t, p)
	for _, w := range []string{
		"My records, not for the customer 2014 Honda Accord",
		"Prepared Nov 21, 2026", "Odometer 91,200 mi",
		"Customer Marcus Bell", "Plate KLM-4821", "VIN 1HGCR2F3XEA104922",
		"Date Odometer Work performed Spent Charged Profit",
		"3 jobs, Mar 2026 to Nov 2026.",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("My records lacks %q:\n%s", w, got)
		}
	}
	sameLines(t, "My records' jobs", sheetRows(t, p), []string{
		"Mar 30, 2026 | 86,900 | Oil change Drain plug was loose | $41.37 | $95.00 | +$53.63",
		"Jul 8, 2026 | 91,200 | Coolant flush | $22.22 | $88.88 | +$66.66",
		"Nov 17, 2026 | — | Brake pads, Rotors " + note + " | $333.33 | $777.77 | +$444.44",
		"Total | $396.92 | $961.65 | +$564.73",
	})
}

// followLink follows the first button, job row link or "← Back" on p whose
// text is label, and fails the test when p has none. The tabs don't count.
func followLink(t *testing.T, b *apptest.Browser, p apptest.Page, label string) apptest.Page {
	t.Helper()
	m := regexp.MustCompile(`<a class="(?:btn|act|back)"[^>]*href="([^"]*)"[^>]*>` + regexp.QuoteMeta(label) + `</a>`).FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no %q link", p.Path, label)
	}
	return b.Get(html.UnescapeString(m[1]))
}

func TestExportOnAVehicleOpensItsPrintoutsArchivedIncluded(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, f150Page, job{date: "2026-10-02", services: []string{"Inspection"}, spent: "12", charged: "60"})
	archive(t, b, f150Page)

	p := followLink(t, b, b.Get(f150Page), "Export")
	if got := exportVehicles(t, p); !strings.Contains(got, "Ford F-150 (archived) *") {
		t.Errorf("Export on the archived F-150 opens the picker on %q", got)
	}
	sameLines(t, "the archived F-150's service history", sheetRows(t, p), []string{"Oct 2, 2026 | — | Inspection"})

	p = b.Get(p.Path + "?vehicle=" + idOf(f150Page) + "&printout=my-records")
	sameLines(t, "the archived F-150's records", sheetRows(t, p), []string{
		"Oct 2, 2026 | — | Inspection | $12.00 | $60.00 | +$48.00",
		"Total | $12.00 | $60.00 | +$48.00",
	})
}

// openCustomerReceipt follows "Customer receipt" on the row of the job with the
// given number on p.
func openCustomerReceipt(t *testing.T, b *apptest.Browser, p apptest.Page, number string) apptest.Page {
	t.Helper()
	m := regexp.MustCompile(`<a class="act" href="([^"]*/jobs/` + number + `/customer-receipt)">Customer receipt</a>`).FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("job %s's row on %s has no \"Customer receipt\"", number, p.Path)
	}
	return b.Get(html.UnescapeString(m[1]))
}

func TestACustomerReceiptShowsTheWorkAndTheTotalPaid(t *testing.T) {
	_, b, accordPage := accordWithJobs(t)

	p := openCustomerReceipt(t, b, b.Get(accordPage), "1002")
	p.Shows(t, "← Back", "For Marcus Bell. Shows the total paid, never what you spent.", "Print / Save PDF")
	if !strings.Contains(p.Body, `<a class="srow on" href="`+accordPage+`" aria-current="page"`) {
		t.Errorf("the vehicle list beside the customer receipt does not show the Accord picked")
	}
	got := sheetText(t, p)
	for _, w := range []string{
		"Receipt Main Street Garage", "No. 1002 Nov 17, 2026",
		"Customer Marcus Bell", "Vehicle 2014 Honda Accord", "Plate KLM-4821", "Odometer —",
		"Work performed",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("the customer receipt lacks %q:\n%s", w, got)
		}
	}
	sameLines(t, "the customer receipt's lines", sheetRows(t, p), []string{"Brake pads", "Rotors", note, "Total paid | $777.77"})
	if !strings.HasSuffix(got, "Thank you.") {
		t.Errorf("the customer receipt does not end with \"Thank you.\":\n%s", got)
	}
	showsNoSpentOrProfit(t, p)
	p.Lacks(t, "$333.33", "+$444.44", "Owner")
	if back := followLink(t, b, p, "← Back"); back.Path != accordPage {
		t.Errorf("← Back leads to %s, want %s", back.Path, accordPage)
	}

	got = sheetText(t, openCustomerReceipt(t, b, b.Get(accordPage), "1001"))
	if !strings.Contains(got, "Odometer 86,900 mi") {
		t.Errorf("the customer receipt for job 1001 lacks its odometer:\n%s", got)
	}
}

func TestEveryJobRowOpensItsCustomerReceiptArchivedIncluded(t *testing.T) {
	_, b := setUp(t)
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, f150Page, job{date: "2026-10-02", services: []string{"Inspection"}, spent: "12", charged: "60"})

	for _, archived := range []bool{false, true} {
		if archived {
			archive(t, b, f150Page)
		}
		for _, from := range []string{f150Page, "/vehicles"} {
			p := openCustomerReceipt(t, b, b.Get(from), "1001")
			if got := sheetText(t, p); !strings.Contains(got, "Customer Dee Rowan Vehicle Ford F-150 Odometer —") || strings.Contains(got, "Plate") {
				t.Errorf("the customer receipt opened from %s (archived %v) reads:\n%s", from, archived, got)
			}
			if back := followLink(t, b, p, "← Back"); back.Path != from {
				t.Errorf("← Back on the customer receipt opened from %s leads to %s", from, back.Path)
			}
		}
	}

	for _, missing := range []string{"/jobs/999/customer-receipt", "/vehicles/999/jobs/1001/customer-receipt", "/vehicles/" + idOf(f150Page) + "/jobs/abc/customer-receipt"} {
		if p := b.Follow(missing); p.Status != http.StatusNotFound {
			t.Errorf("%s got status %d, want 404", missing, p.Status)
		}
	}
}
