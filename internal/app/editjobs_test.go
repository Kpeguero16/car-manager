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

// jobFormAction is where the job form on p sends what he typed.
func jobFormAction(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := regexp.MustCompile(`<form class="entry[^"]*" id="job-form" method="post" action="([^"]*)"`).FindStringSubmatch(p.Body)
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
