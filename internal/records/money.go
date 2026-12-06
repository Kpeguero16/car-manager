package records

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// Totals count a set of jobs and add up what was spent and charged on them.
type Totals struct {
	Jobs    int
	Spent   Cents
	Charged Cents
}

// Profit is charged minus spent over the jobs.
func (t Totals) Profit() Cents { return t.Charged - t.Spent }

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
	Vehicle Vehicle
	Totals
}

// MoneyIn returns the money over the calendar year, with each of its twelve
// months.
func (r *Records) MoneyIn(ctx context.Context, year int) (Money, error) {
	m, err := r.money(ctx, func(month time.Time) (time.Time, bool) {
		return month, month.Year() == year
	})
	if err != nil {
		return Money{}, fmt.Errorf("records: add up the money in %d: %w", year, err)
	}
	months := make([]Span, 12)
	for i := range months {
		months[i].Start = time.Date(year, time.January+time.Month(i), 1, 0, 0, 0, 0, time.UTC)
	}
	for _, s := range m.Spans {
		months[s.Start.Month()-time.January] = s
	}
	m.Spans = months
	return m, nil
}

// MoneyAllTime returns the money over every job, with each year that has a
// job.
func (r *Records) MoneyAllTime(ctx context.Context) (Money, error) {
	m, err := r.money(ctx, func(month time.Time) (time.Time, bool) {
		return time.Date(month.Year(), time.January, 1, 0, 0, 0, 0, time.UTC), true
	})
	if err != nil {
		return Money{}, fmt.Errorf("records: add up the money of all time: %w", err)
	}
	return m, nil
}

// money adds up the jobs of each month that spanOf takes, into spans that
// start where spanOf says.
func (r *Records) money(ctx context.Context, spanOf func(month time.Time) (start time.Time, ok bool)) (Money, error) {
	months, err := r.monthTotals(ctx)
	if err != nil {
		return Money{}, err
	}
	var m Money
	vehicles := map[int64]*VehicleMoney{}
	for _, mt := range months {
		if y, n := mt.month.Year(), len(m.YearsWithJobs); n == 0 || m.YearsWithJobs[n-1] != y {
			m.YearsWithJobs = append(m.YearsWithJobs, y)
		}
		start, ok := spanOf(mt.month)
		if !ok {
			continue
		}
		if n := len(m.Spans); n == 0 || !m.Spans[n-1].Start.Equal(start) {
			m.Spans = append(m.Spans, Span{Start: start})
		}
		m.add(mt.Totals)
		m.Spans[len(m.Spans)-1].add(mt.Totals)
		v, ok := vehicles[mt.vehicle.ID]
		if !ok {
			v = &VehicleMoney{Vehicle: mt.vehicle}
			vehicles[mt.vehicle.ID] = v
		}
		v.add(mt.Totals)
	}
	for _, v := range vehicles {
		m.Vehicles = append(m.Vehicles, *v)
	}
	slices.SortFunc(m.Vehicles, func(a, b VehicleMoney) int {
		return cmp.Or(cmp.Compare(b.Charged, a.Charged), cmp.Compare(a.Vehicle.Name(), b.Vehicle.Name()), cmp.Compare(a.Vehicle.ID, b.Vehicle.ID))
	})
	return m, nil
}

// monthTotal is the jobs of one vehicle in one calendar month.
type monthTotal struct {
	month   time.Time
	vehicle Vehicle
	Totals
}

// monthTotals returns the totals of each vehicle in each month it has a job,
// oldest month first.
func (r *Records) monthTotals(ctx context.Context) ([]monthTotal, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT m.month, m.jobs, m.spent, m.charged, `+vehicleColumns+`
		FROM (SELECT substr(date, 1, 7) AS month, vehicle_id, COUNT(*) AS jobs,
				SUM(spent_cents) AS spent, SUM(charged_cents) AS charged
			FROM jobs GROUP BY month, vehicle_id) m
		JOIN vehicles ON vehicles.id = m.vehicle_id
		ORDER BY m.month`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var totals []monthTotal
	for rows.Next() {
		var mt monthTotal
		var month string
		if mt.vehicle, err = scanVehicle(scanAfter{rows, []any{&month, &mt.Jobs, &mt.Spent, &mt.Charged}}); err != nil {
			return nil, err
		}
		if mt.month, err = time.Parse("2006-01", month); err != nil {
			return nil, err
		}
		totals = append(totals, mt)
	}
	return totals, rows.Err()
}

// scanAfter scans the columns of a row ahead of a vehicle's into first, so
// scanVehicle can read the vehicle the row ends with.
type scanAfter struct {
	rows  *sql.Rows
	first []any
}

func (s scanAfter) Scan(dest ...any) error { return s.rows.Scan(slices.Concat(s.first, dest)...) }
