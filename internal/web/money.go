package web

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"time"

	"garage/internal/money"
	"garage/internal/records"
)

const moneyPath = "/money"

// addMoney parses the Money tab's page and adds its route.
func (s *Server) addMoney() error {
	t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/shell.html", "templates/money.html")
	if err != nil {
		return err
	}
	s.pages["money"] = t
	s.mux.Handle("GET "+moneyPath, s.signedIn(http.HandlerFunc(s.moneyPage)))
	return nil
}

type moneyPage struct {
	shellPage
	money.Money
	// Period is the period the page shows, and Picker lists each period it
	// can show.
	Period period
	Picker []period
	Chart  []barPair
}

// period is a stretch of time Money shows: one calendar year, or all time.
// yearPeriod and allTime set each way the two differ, so the page needn't
// ask which one it has.
type period struct {
	// Link names the period in the picker, and Path is its address.
	Link, Path string
	// Name names the period in the totals: "2026" or "all time".
	Name string
	// ChartHeading heads the chart, and Empty replaces the chart and the
	// table when the period has no jobs.
	ChartHeading, Empty string
	// labelLayout and nameLayout are the time layouts of the text under each
	// pair of bars and of the month or year in the pair's name.
	labelLayout, nameLayout string
}

// yearPeriod is the calendar year, with a pair of bars for each month.
func yearPeriod(year int) period {
	y := strconv.Itoa(year)
	return period{
		Link: y, Path: moneyPath + "?year=" + y, Name: y,
		ChartHeading: "By month", Empty: "No jobs in " + y + ".",
		labelLayout: "Jan", nameLayout: "Jan 2006",
	}
}

// allTime is every job, with a pair of bars for each year.
var allTime = period{
	Link: "All time", Path: moneyPath + "?year=all", Name: "all time",
	ChartHeading: "By year", Empty: "No jobs yet.",
	labelLayout: "2006", nameLayout: "2006",
}

// parseYear reads a year in Money's address only as the picker writes it, as
// in /money?year=2025, so each year has one address. A job's date can have any
// year from 0 to 9999.
func parseYear(q string) (int, bool) {
	n, err := strconv.Atoi(q)
	return n, err == nil && 0 <= n && n <= 9999 && strconv.Itoa(n) == q
}

// chartHeight is the height in pixels of the tallest bar on the chart, and
// of each pair's drawing in money.html.
const chartHeight = 146

// barPair is one pair of bars on the chart, charged on the left and spent on
// the right.
type barPair struct {
	// Name states the period and both amounts, for a screen reader and the
	// tooltip.
	Name           string
	Label          string
	Profit         records.Cents
	Charged, Spent bar
}

// bar is where one bar of the chart starts from the top, and its height.
type bar struct{ Y, Height int }

// yearSpans lays out all time's chart from the years in spans, which has
// each year with a job, oldest first. The chart runs from the earliest of them
// through the later of thisYear and the latest, with an empty span for a year
// that has no job.
func yearSpans(spans []money.Span, thisYear int) []money.Span {
	if len(spans) == 0 {
		return nil
	}
	first, last := spans[0].Start.Year(), max(thisYear, spans[len(spans)-1].Start.Year())
	laid := make([]money.Span, 0, last-first+1)
	for y := first; y <= last; y++ {
		span := money.Span{Start: time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)}
		if i := slices.IndexFunc(spans, func(s money.Span) bool { return s.Start.Year() == y }); i >= 0 {
			span = spans[i]
		}
		laid = append(laid, span)
	}
	return laid
}

// drawChart draws a pair of bars for each span, scaled to the largest amount
// on the chart. labelLayout is the time layout of the text under a pair, and
// nameLayout the time layout of the month or year in its name.
func drawChart(spans []money.Span, labelLayout, nameLayout string) []barPair {
	var top records.Cents
	for _, sp := range spans {
		top = max(top, sp.Charged, sp.Spent)
	}
	scale := func(c records.Cents) bar {
		if top == 0 {
			return bar{Y: chartHeight}
		}
		h := int((c*chartHeight + top/2) / top)
		return bar{Y: chartHeight - h, Height: h}
	}
	pairs := make([]barPair, len(spans))
	for i, sp := range spans {
		pairs[i] = barPair{
			Name:    fmt.Sprintf("%s: charged %s, spent %s", sp.Start.Format(nameLayout), sp.Charged, sp.Spent),
			Label:   sp.Start.Format(labelLayout),
			Profit:  sp.Profit(),
			Charged: scale(sp.Charged),
			Spent:   scale(sp.Spent),
		}
	}
	return pairs
}

// moneyPage shows Money for the period in the address: ?year=2025 for a
// year, ?year=all for all time, and this year when it names none.
func (s *Server) moneyPage(w http.ResponseWriter, r *http.Request) {
	thisYear := s.clock.Now().Year()
	var page moneyPage
	q := r.URL.Query().Get("year")
	if q == "" {
		q = strconv.Itoa(thisYear)
	}
	year, isYear := parseYear(q)
	if q != "all" && !isYear {
		http.NotFound(w, r)
		return
	}
	months, err := s.records.MonthTotals(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var spans []money.Span
	if isYear {
		page.Period = yearPeriod(year)
		page.Money = money.InYear(months, year)
		spans = page.Spans
	} else {
		page.Period = allTime
		page.Money = money.AllTime(months)
		spans = yearSpans(page.Spans, thisYear)
	}
	// The picker lists this year and every year that has a job, newest first,
	// then all time.
	years := slices.Concat(page.YearsWithJobs, []int{thisYear})
	slices.Sort(years)
	for _, y := range slices.Backward(slices.Compact(years)) {
		page.Picker = append(page.Picker, yearPeriod(y))
	}
	page.Picker = append(page.Picker, allTime)
	page.Chart = drawChart(spans, page.Period.labelLayout, page.Period.nameLayout)
	if page.shellPage, err = s.tabShell(r.Context(), moneyPath); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "money", page)
}
