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

// moneyJobs logs jobs on three vehicles over three years, the latest in
// November 2026, where the test clock starts. It returns the vehicles'
// pages.
func moneyJobs(t *testing.T, b *apptest.Browser) (accordPage, f150Page, tacomaPage string) {
	t.Helper()
	accordPage = addVehicle(t, b, accord).Path
	f150Page = addVehicle(t, b, f150).Path
	tacomaPage = addVehicle(t, b, tacoma).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95"})
	logJob(t, b, f150Page, job{date: "2026-11-03", services: []string{"Wiper blades"}, spent: "18.40", charged: "35"})
	logJob(t, b, f150Page, job{date: "2026-03-02", services: []string{"Battery"}, spent: "150", charged: "140"})
	logJob(t, b, accordPage, job{date: "2025-12-30", services: []string{"Brake pads"}, spent: "120", charged: "300"})
	logJob(t, b, tacomaPage, job{date: "2023-06-10", services: []string{"Inspection"}, charged: "50"})
	return accordPage, f150Page, tacomaPage
}

var (
	moneyTotals = regexp.MustCompile(`(?s)<dl class="tiles">(.*?)</dl>`)
	pickerNav   = regexp.MustCompile(`(?s)<nav class="period" aria-label="Period">(.*?)</nav>`)
	pickerLink  = regexp.MustCompile(`<a href="([^"]*)"( aria-current="page")?>(.*?)</a>`)
	moneyTable  = regexp.MustCompile(`(?s)<table class="money">.*?<tbody>(.*?)</tbody>`)
	hrefAttr    = regexp.MustCompile(`href="([^"]*)"`)
	chartPair   = regexp.MustCompile(`(?s)<li>\s*<svg[^>]*aria-label="([^"]*)"[^>]*>.*?<rect class="charged"[^>]*height="(\d+)"/>\s*<rect class="spent"[^>]*height="(\d+)"/>\s*</svg>(.*?)</li>`)
)

// totals reads the three totals at the top of Money.
func totals(t *testing.T, p apptest.Page) string {
	t.Helper()
	m := moneyTotals.FindStringSubmatch(p.Body)
	if m == nil {
		t.Fatalf("%s has no totals", p.Path)
	}
	return text(m[1])
}

// picker reads the period picker on Money as its links' labels, with
// "(shown)" after the period the page shows, and the address of each label.
func picker(t *testing.T, p apptest.Page) (labels []string, links map[string]string) {
	t.Helper()
	nav := pickerNav.FindStringSubmatch(p.Body)
	if nav == nil {
		t.Fatalf("%s has no period picker", p.Path)
	}
	links = map[string]string{}
	for _, a := range pickerLink.FindAllStringSubmatch(nav[1], -1) {
		label := text(a[3])
		links[label] = html.UnescapeString(a[1])
		if a[2] != "" {
			label += " (shown)"
		}
		labels = append(labels, label)
	}
	return labels, links
}

// vehicleRows reads the table by vehicle on Money, top row first, with its
// cells joined by " | " and the address its link opens after "→".
func vehicleRows(p apptest.Page) []string {
	table := moneyTable.FindStringSubmatch(p.Body)
	if table == nil {
		return nil
	}
	var rows []string
	for _, tr := range allJobsTR.FindAllStringSubmatch(table[1], -1) {
		var cells []string
		for _, td := range allJobsCell.FindAllStringSubmatch(tr[1], -1) {
			cells = append(cells, text(td[2]))
		}
		row := strings.Join(cells, " | ")
		if a := hrefAttr.FindStringSubmatch(tr[1]); a != nil {
			row += " → " + html.UnescapeString(a[1])
		}
		rows = append(rows, row)
	}
	return rows
}

// chart reads each pair of bars on Money, left to right, as its name for a
// screen reader, the heights of its charged and spent bars, and the text
// under it.
func chart(p apptest.Page) []string {
	var pairs []string
	for _, m := range chartPair.FindAllStringSubmatch(p.Body, -1) {
		pairs = append(pairs, html.UnescapeString(m[1])+" | "+m[2]+" "+m[3]+" | "+text(m[4]))
	}
	return pairs
}

func TestMoneyOpensOnThisYear(t *testing.T) {
	_, b := setUp(t)
	moneyJobs(t, b)

	p := b.Get("/money")
	if got, want := totals(t, p), "Charged, 2026 $270.00 Spent on parts, 2026 $209.77 Profit, 2026 +$60.23"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	// The tallest bar is March's spent, $150.00, and the others scale to it.
	sameLines(t, "the chart", chart(p), []string{
		"Jan 2026: charged $0.00, spent $0.00 | 0 0 | Jan $0.00",
		"Feb 2026: charged $0.00, spent $0.00 | 0 0 | Feb $0.00",
		"Mar 2026: charged $140.00, spent $150.00 | 136 146 | Mar −$10.00",
		"Apr 2026: charged $0.00, spent $0.00 | 0 0 | Apr $0.00",
		"May 2026: charged $0.00, spent $0.00 | 0 0 | May $0.00",
		"Jun 2026: charged $0.00, spent $0.00 | 0 0 | Jun $0.00",
		"Jul 2026: charged $0.00, spent $0.00 | 0 0 | Jul $0.00",
		"Aug 2026: charged $0.00, spent $0.00 | 0 0 | Aug $0.00",
		"Sep 2026: charged $0.00, spent $0.00 | 0 0 | Sep $0.00",
		"Oct 2026: charged $0.00, spent $0.00 | 0 0 | Oct $0.00",
		"Nov 2026: charged $130.00, spent $59.77 | 127 58 | Nov +$70.23",
		"Dec 2026: charged $0.00, spent $0.00 | 0 0 | Dec $0.00",
	})
	// The chart is drawn on the page, so nothing comes from another site.
	if strings.Contains(p.Body, "://") {
		t.Errorf("Money refers to another site")
	}
}

func TestMoneyPickerListsThisYearEveryYearWithAJobAndAllTime(t *testing.T) {
	_, b := setUp(t)
	accordPage, _, _ := moneyJobs(t, b)
	// A job typed with a later year still gets its year in the picker.
	logJob(t, b, accordPage, job{date: "2027-02-01", services: []string{"Inspection"}, charged: "50"})

	years, links := picker(t, b.Get("/money"))
	sameLines(t, "the picker", years, []string{"2027", "2026 (shown)", "2025", "2023", "All time"})

	p := b.Get(links["2025"])
	if got, want := totals(t, p), "Charged, 2025 $300.00 Spent on parts, 2025 $120.00 Profit, 2025 +$180.00"; got != want {
		t.Errorf("the totals for 2025 read %q, want %q", got, want)
	}
	years, _ = picker(t, p)
	sameLines(t, "the picker on 2025", years, []string{"2027", "2026", "2025 (shown)", "2023", "All time"})
}

func TestMoneyTurnsToTheNewYearByTheClock(t *testing.T) {
	a, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	logJob(t, b, accordPage, job{date: "2026-12-31", services: []string{"Oil change"}, spent: "41.37", charged: "95"})
	logJob(t, b, accordPage, job{date: "2027-01-01", services: []string{"Battery"}, spent: "150", charged: "140"})
	// January and December, the ends of the chart.
	ends := func(p apptest.Page) []string {
		t.Helper()
		pairs := chart(p)
		if len(pairs) != 12 {
			t.Fatalf("the chart has %d pairs of bars, want 12", len(pairs))
		}
		return []string{pairs[0], pairs[11]}
	}

	a.Clock.Advance(time.Date(2026, time.December, 31, 23, 59, 0, 0, time.UTC).Sub(a.Clock.Now()))
	// The session ran out in those 40 days.
	b.SignIn(password)
	p := b.Get("/money")
	if got, want := totals(t, p), "Charged, 2026 $95.00 Spent on parts, 2026 $41.37 Profit, 2026 +$53.63"; got != want {
		t.Errorf("on December 31 the totals read %q, want %q", got, want)
	}
	sameLines(t, "the chart's ends on December 31", ends(p), []string{
		"Jan 2026: charged $0.00, spent $0.00 | 0 0 | Jan $0.00",
		"Dec 2026: charged $95.00, spent $41.37 | 146 64 | Dec +$53.63",
	})

	a.Clock.Advance(time.Minute)
	p = b.Get("/money")
	if got, want := totals(t, p), "Charged, 2027 $140.00 Spent on parts, 2027 $150.00 Profit, 2027 −$10.00"; got != want {
		t.Errorf("on January 1 the totals read %q, want %q", got, want)
	}
	sameLines(t, "the chart's ends on January 1", ends(p), []string{
		"Jan 2027: charged $140.00, spent $150.00 | 136 146 | Jan −$10.00",
		"Dec 2027: charged $0.00, spent $0.00 | 0 0 | Dec $0.00",
	})
	years, _ := picker(t, p)
	sameLines(t, "the picker on January 1", years, []string{"2027 (shown)", "2026", "All time"})
}

func TestMoneyTableListsEachVehicleWithAJobInThePeriodArchivedOnesMarked(t *testing.T) {
	_, b := setUp(t)
	accordPage, f150Page, _ := moneyJobs(t, b)
	archive(t, b, accordPage)

	// The Tacoma has no job in 2026, so it is left out.
	p := b.Get("/money")
	sameLines(t, "the table by vehicle", vehicleRows(p), []string{
		"Ford F-150 · Dee Rowan | 2 | $168.40 | $175.00 | +$6.60 → " + f150Page,
		"2014 Honda Accord archived · Marcus Bell | 1 | $41.37 | $95.00 | +$53.63 → " + accordPage,
	})
	b.Get(accordPage).Shows(t, "2014 Honda Accord archived", "Marcus Bell · KLM-4821")
}

func TestMoneyAllTimeAddsUpEveryJobWithAPairOfBarsPerYear(t *testing.T) {
	a, b := setUp(t)
	accordPage, f150Page, tacomaPage := moneyJobs(t, b)

	_, links := picker(t, b.Get("/money"))
	p := b.Get(links["All time"])
	if got, want := totals(t, p), "Charged, all time $620.00 Spent on parts, all time $329.77 Profit, all time +$290.23"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	years, _ := picker(t, p)
	sameLines(t, "the picker", years, []string{"2026", "2025", "2023", "All time (shown)"})
	// The tallest bar is 2025's charged, $300.00. 2024 has no job, and keeps
	// its place.
	sameLines(t, "the chart", chart(p), []string{
		"2023: charged $50.00, spent $0.00 | 24 0 | 2023 +$50.00",
		"2024: charged $0.00, spent $0.00 | 0 0 | 2024 $0.00",
		"2025: charged $300.00, spent $120.00 | 146 58 | 2025 +$180.00",
		"2026: charged $270.00, spent $209.77 | 131 102 | 2026 +$60.23",
	})
	sameLines(t, "the table by vehicle", vehicleRows(p), []string{
		"2014 Honda Accord · Marcus Bell | 2 | $161.37 | $395.00 | +$233.63 → " + accordPage,
		"Ford F-150 · Dee Rowan | 2 | $168.40 | $175.00 | +$6.60 → " + f150Page,
		"2008 Toyota Tacoma · Marcus Bell | 1 | $0.00 | $50.00 | +$50.00 → " + tacomaPage,
	})

	// The chart reaches this year before it has a job.
	a.Clock.Advance(time.Date(2027, time.January, 5, 9, 0, 0, 0, time.UTC).Sub(a.Clock.Now()))
	b.SignIn(password)
	pairs := chart(b.Get(links["All time"]))
	sameLines(t, "the chart's end in 2027", pairs[max(len(pairs)-2, 0):], []string{
		"2026: charged $270.00, spent $209.77 | 131 102 | 2026 +$60.23",
		"2027: charged $0.00, spent $0.00 | 0 0 | 2027 $0.00",
	})
}

func TestMoneyFollowsAnEditedOrDeletedJob(t *testing.T) {
	_, b := setUp(t)
	accordPage, f150Page, _ := moneyJobs(t, b)

	// Job 1003 is the F-150's battery in March.
	editJob(t, b, b.Get(f150Page), 1003, job{date: "2026-03-02", services: []string{"Battery"}, spent: "150", charged: "199.99"})
	if got, want := totals(t, b.Get("/money")), "Charged, 2026 $329.99 Spent on parts, 2026 $209.77 Profit, 2026 +$120.22"; got != want {
		t.Errorf("after the edit the totals read %q, want %q", got, want)
	}

	// Job 1001 is the Accord's only job in 2026.
	b.Post(jobFormAction(t, openJobLink(t, b, b.Get(accordPage), 1001, "Delete")), nil)
	p := b.Get("/money")
	if got, want := totals(t, p), "Charged, 2026 $234.99 Spent on parts, 2026 $168.40 Profit, 2026 +$66.59"; got != want {
		t.Errorf("after the delete the totals read %q, want %q", got, want)
	}
	sameLines(t, "the table by vehicle", vehicleRows(p), []string{
		"Ford F-150 · Dee Rowan | 2 | $168.40 | $234.99 | +$66.59 → " + f150Page,
	})
}

func TestMoneyForAPeriodWithNoJobsShowsZerosAndAnUnknownPeriodIsNotFound(t *testing.T) {
	_, b := setUp(t)
	p := b.Get("/money?year=all")
	if got, want := totals(t, p), "Charged, all time $0.00 Spent on parts, all time $0.00 Profit, all time $0.00"; got != want {
		t.Errorf("with no jobs the totals read %q, want %q", got, want)
	}
	p.Shows(t, "No jobs yet.")

	logJob(t, b, addVehicle(t, b, accord).Path, job{date: "2026-11-18", services: []string{"Oil change"}, charged: "95"})
	p = b.Get("/money?year=2019")
	if got, want := totals(t, p), "Charged, 2019 $0.00 Spent on parts, 2019 $0.00 Profit, 2019 $0.00"; got != want {
		t.Errorf("for 2019 the totals read %q, want %q", got, want)
	}
	p.Shows(t, "No jobs in 2019.")
	if pairs, rows := chart(p), vehicleRows(p); pairs != nil || rows != nil {
		t.Errorf("2019 shows the chart %v and the table %v, want neither", pairs, rows)
	}

	for _, year := range []string{"nope", "20190", "-2019", "2019.0", "007"} {
		if p := b.Follow("/money?year=" + year); p.Status != http.StatusNotFound {
			t.Errorf("/money?year=%s got status %d, want 404", year, p.Status)
		}
	}
}
