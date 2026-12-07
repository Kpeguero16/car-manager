package app_test

import (
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// openJobLink follows the job row's link named label, "Edit" or "Delete",
// for the job with the given number.
func openJobLink(t *testing.T, b *apptest.Browser, p apptest.Page, number int, label string) apptest.Page {
	t.Helper()
	link := regexp.MustCompile(`<a[^>]*href="([^"]*/jobs/` + strconv.Itoa(number) + `/` + strings.ToLower(label) + `)"[^>]*>` + label + `</a>`).FindStringSubmatch(p.Body)
	if link == nil {
		t.Fatalf("%s has no %q link for job %d", p.Path, label, number)
	}
	return b.Get(html.UnescapeString(link[1]))
}

// jobFormAction is where the job form on p sends what he typed, or where the
// question in its place sends his answer.
func jobFormAction(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := regexp.MustCompile(`<form class="entry[^"]*" id="job-(?:form|question)" method="post" action="([^"]*)"`).FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no job form", p.Path)
	}
	return html.UnescapeString(m[1])
}

// editJob opens "Edit" on the job's row on p, fills in the form with j and
// saves it.
func editJob(t *testing.T, b *apptest.Browser, p apptest.Page, number int, j job) apptest.Page {
	t.Helper()
	return b.Post(jobFormAction(t, openJobLink(t, b, p, number, "Edit")), j.form())
}

func TestEditOpensASavedJobWithEveryFieldFilledIn(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	p := logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change", "Wiper blades"}, odometer: "84250", spent: "41.37", charged: "95", note: "Drain plug was loose"})

	p = openJobLink(t, b, p, 1001, "Edit")
	p.Shows(t, "Edit job 1001", "Save job", "Cancel")
	for _, field := range [][2]string{
		{"date", "2026-11-18"}, {"service", "Oil change"}, {"service", "Wiper blades"},
		{"odometer", "84250"}, {"spent", "41.37"}, {"charged", "95.00"}, {"note", "Drain plug was loose"},
		// The saved amounts are his, so adding a service leaves them alone.
		{"spent_typed", "1"}, {"charged_typed", "1"},
	} {
		if !regexp.MustCompile(`name="` + field[0] + `"[^>]*value="` + regexp.QuoteMeta(field[1]) + `"`).MatchString(p.Body) {
			t.Errorf("the edit form lacks %s %q", field[0], field[1])
		}
	}
	if !strings.Contains(p.Body, `href="`+accordPage+`">Cancel</a>`) {
		t.Errorf("Cancel does not lead back to the vehicle")
	}
}

func TestEditingAJobChangesEachFieldAndKeepsItsNumber(t *testing.T) {
	saved := job{date: "2026-11-18", services: []string{"Oil change"}, odometer: "84250", spent: "41.37", charged: "95", note: "Drain plug was loose"}
	for _, tc := range []struct {
		field   string
		change  func(*job)
		row     jobRow
		heading string
	}{
		{"date", func(j *job) { j.date = "2026-10-02" },
			jobRow{"Oct 2, 2026", "Oil change Drain plug was loose", "84,250", "$41.37", "$95.00", "+$53.63", true},
			"Marcus Bell · KLM-4821 · 84,250 mi"},
		{"services", func(j *job) { j.services = []string{"Brake pads", "Oil change"} },
			jobRow{"Nov 18, 2026", "Brake pads, Oil change Drain plug was loose", "84,250", "$41.37", "$95.00", "+$53.63", true},
			"Charged $95.00 · Spent $41.37"},
		{"odometer", func(j *job) { j.odometer = "84,520" },
			jobRow{"Nov 18, 2026", "Oil change Drain plug was loose", "84,520", "$41.37", "$95.00", "+$53.63", true},
			"Marcus Bell · KLM-4821 · 84,520 mi"},
		// With no reading left, the heading shows none.
		{"odometer cleared", func(j *job) { j.odometer = "" },
			jobRow{"Nov 18, 2026", "Oil change Drain plug was loose", "", "$41.37", "$95.00", "+$53.63", true},
			"Marcus Bell · KLM-4821 Charged $95.00"},
		{"spent", func(j *job) { j.spent = "50" },
			jobRow{"Nov 18, 2026", "Oil change Drain plug was loose", "84,250", "$50.00", "$95.00", "+$45.00", true},
			"Charged $95.00 · Spent $50.00 · Profit +$45.00"},
		{"charged", func(j *job) { j.charged = "120.50" },
			jobRow{"Nov 18, 2026", "Oil change Drain plug was loose", "84,250", "$41.37", "$120.50", "+$79.13", true},
			"Charged $120.50 · Spent $41.37 · Profit +$79.13"},
		{"note", func(j *job) { j.note = "" },
			jobRow{"Nov 18, 2026", "Oil change", "84,250", "$41.37", "$95.00", "+$53.63", true},
			"Charged $95.00 · Spent $41.37 · Profit +$53.63"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			b, accordPage := vehicleWithJobs(t)
			p := logJob(t, b, accordPage, saved)
			j := saved
			tc.change(&j)
			p = editJob(t, b, p, 1001, j)
			if p.Status != http.StatusOK || p.Path != accordPage {
				t.Fatalf("saving the edit ended on %s with status %d, want %s", p.Path, p.Status, accordPage)
			}
			p.Shows(t, "Saved job 1001: "+strings.Split(tc.row.work, " Drain")[0]+".", tc.heading)
			if got := jobRows(t, p); !sameRows(got, []jobRow{tc.row}) {
				t.Errorf("the job list is %v, want %v", got, tc.row)
			}
		})
	}
}

func TestEditingAJobOnAllJobsCanMoveItToAnotherVehicle(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, odometer: "84250", spent: "41.37", charged: "95"})
	p := logJob(t, b, accordPage, job{date: "2026-10-02", services: []string{"Battery"}, odometer: "84000", spent: "150", charged: "140"})

	edit := openJobLink(t, b, b.Get("/vehicles"), 1001, "Edit")
	if got := pickedVehicle(t, edit); got != "2014 Honda Accord" {
		t.Errorf("the edit form picks %q, want the job's 2014 Honda Accord", got)
	}
	edit.Lacks(t, "+ New vehicle…")
	if !strings.Contains(edit.Body, `href="/vehicles">Cancel</a>`) {
		t.Errorf("Cancel does not lead back to All jobs")
	}

	form := job{date: "2026-11-18", services: []string{"Oil change"}, odometer: "1200", spent: "41.37", charged: "95"}.form()
	form.Set("vehicle", idOf(f150Page))
	p = b.Post(jobFormAction(t, edit), form)
	if p.Status != http.StatusOK || p.Path != "/vehicles" {
		t.Fatalf("saving the edit ended on %s with status %d, want All jobs", p.Path, p.Status)
	}
	p.Shows(t, "Saved job 1001 on the Ford F-150: Oil change.")
	sameLines(t, "the list on All jobs", allJobsRows(t, p), []string{
		"November 2026 · 1 job | $41.37 | $95.00 | +$53.63",
		"Nov 18 | Ford F-150 · Dee Rowan | Oil change | $41.37 | $95.00 | +$53.63",
		"October 2026 · 1 job | $150.00 | $140.00 | −$10.00",
		"Oct 2 | 2014 Honda Accord · Marcus Bell | Battery | $150.00 | $140.00 | −$10.00",
	})
	if got, want := allJobsTotals(t, p), "All jobs · 2 Spent $191.37 Charged $235.00 Profit +$43.63"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	// Each vehicle's totals and latest odometer follow the job.
	b.Get(accordPage).Shows(t, "Marcus Bell · KLM-4821 · 84,000 mi", "Charged $140.00 · Spent $150.00 · Profit −$10.00")
	b.Get(f150Page).Shows(t, "Dee Rowan · 1,200 mi", "Charged $95.00 · Spent $41.37 · Profit +$53.63")
}

func TestARefusedEditKeepsWhatHeTypedAndChangesNothing(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	saved := logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95"})

	p := editJob(t, b, saved, 1001, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "-5", charged: "95", note: "Typo"})
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("a negative amount got status %d, want 422", p.Status)
	}
	p.Shows(t, "The amount spent can't be negative.", "Edit job 1001", "Save job")
	if !strings.Contains(p.Body, `value="-5"`) || !strings.Contains(p.Body, `value="Typo"`) {
		t.Errorf("the refused edit lost what he typed")
	}

	// On "All jobs", a refused edit keeps the vehicle he picked, and a
	// vehicle that doesn't exist puts him back in the picker.
	f150Page := addVehicle(t, b, f150).Path
	edit := openJobLink(t, b, b.Get("/vehicles"), 1001, "Edit")
	form := job{date: "2026-11-18"}.form()
	form.Set("vehicle", idOf(f150Page))
	p = b.Post(jobFormAction(t, edit), form)
	p.Shows(t, "The job needs at least one service.", "Edit job 1001")
	if got := pickedVehicle(t, p); got != "Ford F-150" {
		t.Errorf("the refused edit picks %q, want the Ford F-150", got)
	}
	form = job{date: "2026-11-18", services: []string{"Oil change"}}.form()
	form.Set("vehicle", "99")
	p = b.Post(jobFormAction(t, edit), form)
	p.Shows(t, "Pick the vehicle the job was on.", "Edit job 1001")

	want := []jobRow{{"Nov 18, 2026", "Oil change", "", "$41.37", "$95.00", "+$53.63", false}}
	if got := jobRows(t, b.Get(accordPage)); !sameRows(got, want) {
		t.Errorf("after the refused edits the job is %v, want %v", got, want)
	}
}

func TestAJobThatDoesNotExistCannotBeEditedOrDeleted(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}})
	form := job{date: "2026-11-18", services: []string{"Battery"}}.form()
	for _, path := range []string{"/jobs/1002", accordPage + "/jobs/1002", f150Page + "/jobs/1001", "/jobs/x"} {
		for _, p := range []apptest.Page{b.Follow(path + "/edit"), b.Post(path, form), b.Follow(path + "/delete"), b.Post(path+"/delete", nil)} {
			if p.Status != http.StatusNotFound {
				t.Errorf("%s got status %d, want 404", path, p.Status)
			}
		}
	}
	if got := jobRows(t, b.Get(accordPage)); len(got) != 1 || got[0].work != "Oil change" {
		t.Errorf("the Accord's jobs are %v", got)
	}
}

func TestDeleteAsksFirstThenRemovesTheJobAndItsNumberIsNeverUsedAgain(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	logJob(t, b, accordPage, job{date: "2026-10-02", services: []string{"Battery"}, odometer: "84000", spent: "150", charged: "140"})
	p := logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, odometer: "84250", spent: "41.37", charged: "95"})

	ask := openJobLink(t, b, p, 1002, "Delete")
	ask.Shows(t, "Delete job 1002 from Nov 18, 2026: Oil change? You can't undo this.", "Cancel", "Delete job")
	if !strings.Contains(ask.Body, `href="`+accordPage+`">Cancel</a>`) {
		t.Errorf("Cancel does not lead back to the vehicle")
	}
	// Asking deletes nothing.
	if got := len(jobRows(t, b.Get(accordPage))); got != 2 {
		t.Fatalf("after the question the vehicle has %d jobs, want 2", got)
	}

	p = b.Post(jobFormAction(t, ask), nil)
	if p.Status != http.StatusOK || p.Path != accordPage {
		t.Fatalf("deleting ended on %s with status %d, want %s", p.Path, p.Status, accordPage)
	}
	p.Shows(t, "Deleted job 1002.", "Marcus Bell · KLM-4821 · 84,000 mi", "Charged $140.00 · Spent $150.00 · Profit −$10.00")
	want := []jobRow{{"Oct 2, 2026", "Battery", "84,000", "$150.00", "$140.00", "−$10.00", false}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("after the delete the job list is %v, want %v", got, want)
	}

	// The next job gets a fresh number, not the deleted one's.
	p = logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Wiper blades"}})
	p.Shows(t, "Saved job 1003: Wiper blades.")
}

func TestDeletingOnAllJobsUpdatesItsTotals(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95"})
	logJob(t, b, f150Page, job{date: "2026-11-03", services: []string{"Wiper blades"}, spent: "18.40", charged: "35"})

	ask := openJobLink(t, b, b.Get("/vehicles"), 1001, "Delete")
	ask.Shows(t, "Delete job 1001 from Nov 18, 2026 on the 2014 Honda Accord: Oil change? You can't undo this.")
	if !strings.Contains(ask.Body, `href="/vehicles">Cancel</a>`) {
		t.Errorf("Cancel does not lead back to All jobs")
	}
	p := b.Post(jobFormAction(t, ask), nil)
	if p.Path != "/vehicles" {
		t.Fatalf("deleting on All jobs ended on %s", p.Path)
	}
	p.Shows(t, "Deleted job 1001.")
	sameLines(t, "the list on All jobs", allJobsRows(t, p), []string{
		"November 2026 · 1 job | $18.40 | $35.00 | +$16.60",
		"Nov 3 | Ford F-150 · Dee Rowan | Wiper blades | $18.40 | $35.00 | +$16.60",
	})
	if got, want := allJobsTotals(t, p), "All jobs · 1 Spent $18.40 Charged $35.00 Profit +$16.60"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	b.Get(accordPage).Shows(t, "Nothing logged for this vehicle yet.", "Charged $0.00 · Spent $0.00 · Profit $0.00")
}

func TestWhenTwoBrowsersSaveTheSameJobTheLaterSaveWins(t *testing.T) {
	_, b := setUp(t)
	other := b.Copy()
	accordPage := addVehicle(t, b, accord).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "40", charged: "90"})

	// Both open the job before either saves.
	first := openJobLink(t, b, b.Get(accordPage), 1001, "Edit")
	second := openJobLink(t, other, other.Get(accordPage), 1001, "Edit")
	b.Post(jobFormAction(t, first), job{date: "2026-11-18", services: []string{"Oil change"}, spent: "40", charged: "100"}.form())
	p := other.Post(jobFormAction(t, second), job{date: "2026-11-17", services: []string{"Brake pads"}, spent: "60", charged: "150"}.form())

	want := []jobRow{{"Nov 17, 2026", "Brake pads", "", "$60.00", "$150.00", "+$90.00", true}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("after both saves the job is %v, want the later save %v", got, want)
	}
	// A save after the job was deleted finds nothing to save.
	b.Post(accordPage+"/jobs/1001/delete", nil)
	if p := other.Post(jobFormAction(t, second), job{date: "2026-11-17", services: []string{"Brake pads"}}.form()); p.Status != http.StatusNotFound {
		t.Errorf("saving a deleted job got status %d, want 404", p.Status)
	}
}

// removedServices reads the services the job form fills in amounts for but
// doesn't suggest: name, then spent and charged.
func removedServices(t *testing.T, p apptest.Page) []string {
	t.Helper()
	list := regexp.MustCompile(`(?s)<datalist id="removed-services">(.*?)</datalist>`).FindStringSubmatch(p.Body)
	if list == nil {
		t.Fatalf("%s has no list of removed services", p.Path)
	}
	var got []string
	for _, m := range regexp.MustCompile(`<option value="([^"]*)" data-spent="([^"]*)" data-charged="([^"]*)">`).FindAllStringSubmatch(list[1], -1) {
		got = append(got, html.UnescapeString(m[1])+" "+m[2]+" "+m[3])
	}
	return got
}

func TestTheJobFormKnowsARemovedServicesAmountsWithoutSuggestingIt(t *testing.T) {
	b, accordPage := hiddenOilChange(t)
	addService(t, b, service{"Tire rotation", "30", "0"})
	for _, path := range []string{accordPage, "/vehicles"} {
		p := b.Get(path)
		if got := strings.Join(priceList(t, p), "|"); got != "Tire rotation 0.00 30.00" {
			t.Errorf("the job form on %s suggests %q", path, got)
		}
		if got := strings.Join(removedServices(t, p), "|"); got != "Oil change 38.00 85.00" {
			t.Errorf("the job form on %s knows the removed services %q", path, got)
		}
	}
}

func TestARemovedServiceGoesWhenNoJobUsesItAnyMore(t *testing.T) {
	for _, how := range []string{"delete", "edit"} {
		t.Run(how, func(t *testing.T) {
			b, accordPage := hiddenOilChange(t)
			p := b.Get(accordPage)
			if how == "delete" {
				b.Post(jobFormAction(t, openJobLink(t, b, p, 1001, "Delete")), nil)
			} else {
				editJob(t, b, p, 1001, job{date: "2026-11-20", services: []string{"Battery", "Tire rotation"}, spent: "38", charged: "85"})
			}
			if got := removedServices(t, b.Get(accordPage)); len(got) != 0 {
				t.Errorf("after the last job with it went, the form still knows %v", got)
			}
			// Typed again, it is a new service and takes the job's amounts.
			p = logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Oil change"}, spent: "1", charged: "2"})
			if got := strings.Join(priceList(t, p), "|"); !strings.Contains(got, "Oil change 1.00 2.00") {
				t.Errorf("the job form picks from %q, want Oil change at the new job's amounts", got)
			}
		})
	}
}
