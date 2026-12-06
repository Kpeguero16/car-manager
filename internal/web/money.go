package web

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"time"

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
	records.Money
	// Period names the period in the totals: "2026" or "all time".
	Period  string
	AllTime bool
	Picker  []periodLink
	Chart   []barPair
}

// periodLink is one period in the picker, with the address that shows it.
type periodLink struct {
	Label, Path string
	Shown       bool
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
func yearSpans(spans []records.Span, thisYear int) []records.Span {
	if len(spans) == 0 {
		return nil
	}
	first, last := spans[0].Start.Year(), max(thisYear, spans[len(spans)-1].Start.Year())
	laid := make([]records.Span, 0, last-first+1)
	for y := first; y <= last; y++ {
		span := records.Span{Start: time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)}
		if i := slices.IndexFunc(spans, func(s records.Span) bool { return s.Start.Year() == y }); i >= 0 {
			span = spans[i]
		}
		laid = append(laid, span)
	}
	return laid
}

// drawChart scales the bars to the largest amount on the chart. label is the
// layout of the text under a pair, and name the layout of the period in its
// name.
func drawChart(bars []records.Span, label, name string) []barPair {
	var top records.Cents
	for _, b := range bars {
		top = max(top, b.Charged, b.Spent)
	}
	scale := func(c records.Cents) bar {
		if top == 0 {
			return bar{Y: chartHeight}
		}
		h := int((c*chartHeight + top/2) / top)
		return bar{Y: chartHeight - h, Height: h}
	}
	pairs := make([]barPair, len(bars))
	for i, b := range bars {
		pairs[i] = barPair{
			Name:    fmt.Sprintf("%s: charged %s, spent %s", b.Start.Format(name), b.Charged, b.Spent),
			Label:   b.Start.Format(label),
			Profit:  b.Profit(),
			Charged: scale(b.Charged),
			Spent:   scale(b.Spent),
		}
	}
	return pairs
}

// moneyPage shows Money for the period in the address: ?year=2025 for a
// year, ?year=all for all time, and this year when it names none.
func (s *Server) moneyPage(w http.ResponseWriter, r *http.Request) {
	thisYear := s.clock.Now().Year()
	page := moneyPage{shellPage: shellPage{Tabs: Tabs}}
	for _, tab := range Tabs {
		if tab.Path == moneyPath {
			page.Tab = tab
		}
	}
	q := r.URL.Query().Get("year")
	if q == "" {
		q = strconv.Itoa(thisYear)
	}
	year, isYear := parseYear(q)
	var err error
	switch {
	case q == "all":
		page.AllTime, page.Period = true, "all time"
		page.Money, err = s.records.MoneyAllTime(r.Context())
	case isYear:
		page.Period = strconv.Itoa(year)
		page.Money, err = s.records.MoneyIn(r.Context(), year)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The picker lists this year and every year that has a job, newest first.
	years := slices.Concat(page.YearsWithJobs, []int{thisYear})
	slices.Sort(years)
	years = slices.Compact(years)
	for _, y := range slices.Backward(years) {
		page.Picker = append(page.Picker, periodLink{Label: strconv.Itoa(y), Path: fmt.Sprintf("%s?year=%d", moneyPath, y), Shown: !page.AllTime && y == year})
	}
	page.Picker = append(page.Picker, periodLink{Label: "All time", Path: moneyPath + "?year=all", Shown: page.AllTime})
	if page.AllTime {
		page.Chart = drawChart(yearSpans(page.Spans, thisYear), "2006", "2006")
	} else {
		page.Chart = drawChart(page.Spans, "Jan", "Jan 2006")
	}
	s.render(w, r, http.StatusOK, "money", page)
}
