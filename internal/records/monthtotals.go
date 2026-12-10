package records

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// MonthTotal is the jobs of one vehicle in one calendar month, counted and
// added up.
type MonthTotal struct {
	// Month is the first day of the month.
	Month   time.Time
	Vehicle Vehicle
	Jobs    int
	Spent   Cents
	Charged Cents
}

// MonthTotals returns the totals of each vehicle in each month it has a job,
// archived vehicles included, oldest month first. It reads them all in one
// query, for the money package to add up over a period.
func (r *Records) MonthTotals(ctx context.Context) ([]MonthTotal, error) {
	totals, err := r.monthTotals(ctx)
	if err != nil {
		return nil, fmt.Errorf("records: add up each vehicle's jobs by month: %w", err)
	}
	return totals, nil
}

func (r *Records) monthTotals(ctx context.Context) ([]MonthTotal, error) {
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
	var totals []MonthTotal
	for rows.Next() {
		var mt MonthTotal
		var month string
		if mt.Vehicle, err = scanVehicle(scanAfter{rows, []any{&month, &mt.Jobs, &mt.Spent, &mt.Charged}}); err != nil {
			return nil, err
		}
		if mt.Month, err = time.Parse("2006-01", month); err != nil {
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
