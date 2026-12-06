package records

import (
	"cmp"
	"context"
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
	// Bars are the chart's pairs of bars, oldest first: for a year, each of
	// its twelve months, and for all time, each of Years.
	Bars []Bar
	// Vehicles are the vehicles with a job in the period, archived ones
	// included, highest charged first and then by name.
	Vehicles []VehicleMoney
	// Years are the years the period picker lists, newest first: this year
	// and every year that has a job, later years included.
	Years []int
}

// Bar is one pair of bars on the chart: a month or a year, with its totals.
type Bar struct {
	// Start is the first day of the month or the year.
	Start time.Time
	Totals
}

// VehicleMoney is one vehicle's jobs in a period.
type VehicleMoney struct {
	Vehicle Vehicle
	Totals
}

// MoneyIn returns the money over the calendar year, with a bar for each of
// its twelve months. thisYear is the year it is now.
func (r *Records) MoneyIn(ctx context.Context, year, thisYear int) (Money, error) {
	m, err := r.money(ctx, year, false, thisYear)
	if err != nil {
		return Money{}, fmt.Errorf("records: add up the money in %d: %w", year, err)
	}
	return m, nil
}

// MoneyAllTime returns the money over every job, with a bar for each of the
// picker's years. thisYear is the year it is now.
func (r *Records) MoneyAllTime(ctx context.Context, thisYear int) (Money, error) {
	m, err := r.money(ctx, 0, true, thisYear)
	if err != nil {
		return Money{}, fmt.Errorf("records: add up the money of all time: %w", err)
	}
	return m, nil
}

// money adds up the jobs in the calendar year, or every job when allTime.
func (r *Records) money(ctx context.Context, year int, allTime bool, thisYear int) (Money, error) {
	months, err := r.monthTotals(ctx)
	if err != nil {
		return Money{}, err
	}
	m := Money{Years: years(months, thisYear)}
	if allTime {
		for _, y := range slices.Backward(m.Years) {
			m.Bars = append(m.Bars, Bar{Start: time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)})
		}
	} else {
		for month := time.January; month <= time.December; month++ {
			m.Bars = append(m.Bars, Bar{Start: time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)})
		}
	}
	vehicles := map[int64]*VehicleMoney{}
	for _, mt := range months {
		// The month's jobs go in its year's bar for all time, or else in its
		// own bar, which a month of another year doesn't have.
		i := slices.IndexFunc(m.Bars, func(b Bar) bool {
			return b.Start.Year() == mt.month.Year() && (allTime || b.Start.Month() == mt.month.Month())
		})
		if i < 0 {
			continue
		}
		m.add(mt.Totals)
		m.Bars[i].add(mt.Totals)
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

// years returns thisYear and every year in months, newest first.
func years(months []monthTotal, thisYear int) []int {
	ys := []int{thisYear}
	for _, mt := range months {
		if y := mt.month.Year(); !slices.Contains(ys, y) {
			ys = append(ys, y)
		}
	}
	slices.Sort(ys)
	slices.Reverse(ys)
	return ys
}

// monthTotal is the jobs of one vehicle in one calendar month.
type monthTotal struct {
	month   time.Time
	vehicle Vehicle
	Totals
}

// monthTotals returns the totals of each vehicle in each month it has a job.
func (r *Records) monthTotals(ctx context.Context) ([]monthTotal, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT m.month, m.jobs, m.spent, m.charged, `+vehicleColumns+`
		FROM (SELECT substr(date, 1, 7) AS month, vehicle_id, COUNT(*) AS jobs,
				SUM(spent_cents) AS spent, SUM(charged_cents) AS charged
			FROM jobs GROUP BY month, vehicle_id) m
		JOIN vehicles ON vehicles.id = m.vehicle_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var totals []monthTotal
	for rows.Next() {
		var mt monthTotal
		var month string
		v := &mt.vehicle
		if err := rows.Scan(&month, &mt.Jobs, &mt.Spent, &mt.Charged,
			&v.ID, &v.Year, &v.Make, &v.Model, &v.Customer, &v.Plate, &v.VIN, &v.Archived, &v.HasJobs); err != nil {
			return nil, err
		}
		if mt.month, err = time.Parse("2006-01", month); err != nil {
			return nil, err
		}
		totals = append(totals, mt)
	}
	return totals, rows.Err()
}
