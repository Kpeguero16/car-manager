// Package money adds up what the mechanic charged and spent over a period,
// one calendar year or all time, by month or year and by vehicle.
package money

import (
	"cmp"
	"slices"
	"time"

	"garage/internal/records"
)

// Totals count a set of jobs and add up what was spent and charged on them.
type Totals struct {
	Jobs    int
	Spent   records.Cents
	Charged records.Cents
}

// Profit is charged minus spent over the jobs.
func (t Totals) Profit() records.Cents { return t.Charged - t.Spent }

func (t *Totals) add(o Totals) {
	t.Jobs += o.Jobs
	t.Spent += o.Spent
	t.Charged += o.Charged
}

// Money is what the mechanic charged and spent over a period: one calendar
// year, or all time.
type Money struct {
	Totals
	// Spans split the period, oldest first: a year into each of its twelve
	// months, and all time into each year that has a job.
	Spans []Span
	// Vehicles are the vehicles with a job in the period, archived ones
	// included, highest charged first and then by name.
	Vehicles []VehicleMoney
	// YearsWithJobs are the years that have a job, in the period or not,
	// oldest first.
	YearsWithJobs []int
}

// Span is a month or a year, with the totals of its jobs.
type Span struct {
	// Start is the first day of the month or the year.
	Start time.Time
	Totals
}

// VehicleMoney is one vehicle's jobs in a period.
type VehicleMoney struct {
	Vehicle records.Vehicle
	Totals
}

// InYear returns the money over the calendar year, with each of its twelve
// months. months is each vehicle's totals by month, oldest first, as
// records.MonthTotals reads them.
func InYear(months []records.MonthTotal, year int) Money {
	m := addUp(months, func(month time.Time) (time.Time, bool) {
		return month, month.Year() == year
	})
	spans := make([]Span, 12)
	for i := range spans {
		spans[i].Start = time.Date(year, time.January+time.Month(i), 1, 0, 0, 0, 0, time.UTC)
	}
	for _, s := range m.Spans {
		spans[s.Start.Month()-time.January] = s
	}
	m.Spans = spans
	return m
}

// AllTime returns the money over every job, with each year that has a job.
// months is each vehicle's totals by month, oldest first, as
// records.MonthTotals reads them.
func AllTime(months []records.MonthTotal) Money {
	return addUp(months, func(month time.Time) (time.Time, bool) {
		return time.Date(month.Year(), time.January, 1, 0, 0, 0, 0, time.UTC), true
	})
}

// addUp adds up the jobs of each month that spanOf takes, into spans that
// start where spanOf says.
func addUp(months []records.MonthTotal, spanOf func(month time.Time) (start time.Time, ok bool)) Money {
	var m Money
	vehicles := map[int64]*VehicleMoney{}
	for _, mt := range months {
		if y, n := mt.Month.Year(), len(m.YearsWithJobs); n == 0 || m.YearsWithJobs[n-1] != y {
			m.YearsWithJobs = append(m.YearsWithJobs, y)
		}
		start, ok := spanOf(mt.Month)
		if !ok {
			continue
		}
		if n := len(m.Spans); n == 0 || !m.Spans[n-1].Start.Equal(start) {
			m.Spans = append(m.Spans, Span{Start: start})
		}
		t := Totals{Jobs: mt.Jobs, Spent: mt.Spent, Charged: mt.Charged}
		m.add(t)
		m.Spans[len(m.Spans)-1].add(t)
		v, ok := vehicles[mt.Vehicle.ID]
		if !ok {
			v = &VehicleMoney{Vehicle: mt.Vehicle}
			vehicles[mt.Vehicle.ID] = v
		}
		v.add(t)
	}
	for _, v := range vehicles {
		m.Vehicles = append(m.Vehicles, *v)
	}
	slices.SortFunc(m.Vehicles, func(a, b VehicleMoney) int {
		return cmp.Or(cmp.Compare(b.Charged, a.Charged), cmp.Compare(a.Vehicle.Name(), b.Vehicle.Name()), cmp.Compare(a.Vehicle.ID, b.Vehicle.ID))
	})
	return m
}
