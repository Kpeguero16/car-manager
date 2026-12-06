package app_test

import (
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"garage/internal/apptest"
)

// moneyJobs logs jobs on three vehicles over three years, the latest in
// November 2026, where the test clock starts. It returns the vehicles'
// pages.
func moneyJobs(t *testing.T, b *apptest.Browser) (accordPage, f150Page string) {
	t.Helper()
	accordPage = addVehicle(t, b, accord).Path
	f150Page = addVehicle(t, b, f150).Path
	tacomaPage := addVehicle(t, b, tacoma).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95"})
	logJob(t, b, f150Page, job{date: "2026-11-03", services: []string{"Wiper blades"}, spent: "18.40", charged: "35"})
	logJob(t, b, f150Page, job{date: "2026-03-02", services: []string{"Battery"}, spent: "150", charged: "140"})
	logJob(t, b, accordPage, job{date: "2025-12-30", services: []string{"Brake pads"}, spent: "120", charged: "300"})
	logJob(t, b, tacomaPage, job{date: "2023-06-10", services: []string{"Inspection"}, charged: "50"})
	return accordPage, f150Page
}

var (
	moneyTotals = regexp.MustCompile(`(?s)<dl class="tiles">(.*?)</dl>`)
	pickerNav   = regexp.MustCompile(`(?s)<nav class="period" aria-label="Period">(.*?)</nav>`)
	pickerLink  = regexp.MustCompile(`<a href="([^"]*)"( aria-current="page")?>(.*?)</a>`)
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

func TestThePickerListsThisYearEveryYearWithAJobAndAllTime(t *testing.T) {
	_, b := setUp(t)
	accordPage, _ := moneyJobs(t, b)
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
