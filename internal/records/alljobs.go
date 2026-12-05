package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// VehicleJob is a job with the vehicle it was on.
type VehicleJob struct {
	Job
	Vehicle Vehicle
}

// Month is the jobs of one calendar month, newest first, with their totals.
type Month struct {
	// Start is the first day of the month.
	Start   time.Time
	Jobs    []VehicleJob
	Spent   Cents
	Charged Cents
}

// Profit is charged minus spent over the month's jobs.
func (m Month) Profit() Cents { return m.Charged - m.Spent }

// EveryJob is every job on every vehicle, grouped by month, newest month
// first, with the totals of them all.
type EveryJob struct {
	Months  []Month
	Count   int
	Spent   Cents
	Charged Cents
}

// Profit is charged minus spent over every job.
func (e EveryJob) Profit() Cents { return e.Charged - e.Spent }

// AllJobs returns every job on every vehicle, grouped by month. Within a
// month jobs are newest first, and jobs on the same date are in the reverse
// of the order they were saved, as JobsOf lists them.
func (r *Records) AllJobs(ctx context.Context) (EveryJob, error) {
	e, err := r.allJobs(ctx)
	if err != nil {
		return EveryJob{}, fmt.Errorf("records: list every job: %w", err)
	}
	return e, nil
}

func (r *Records) allJobs(ctx context.Context) (EveryJob, error) {
	var e EveryJob
	rows, err := r.db.QueryContext(ctx,
		`SELECT j.id, j.date, j.odometer, j.spent_cents, j.charged_cents, j.note,
			v.id, COALESCE(CAST(v.year AS TEXT), ''), v.make, v.model, v.customer, v.plate, v.vin
		FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id
		ORDER BY j.date DESC, j.id DESC`)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	// where finds a job by its number: its month and its place there.
	type place struct{ month, job int }
	where := map[int64]place{}
	for rows.Next() {
		var j VehicleJob
		var date string
		var odometer sql.NullInt64
		v := &j.Vehicle
		if err := rows.Scan(&j.Number, &date, &odometer, &j.Spent, &j.Charged, &j.Note,
			&v.ID, &v.Year, &v.Make, &v.Model, &v.Customer, &v.Plate, &v.VIN); err != nil {
			return e, err
		}
		if j.Date, err = time.Parse(DateLayout, date); err != nil {
			return e, err
		}
		j.Odometer = Odometer{Reading: odometer.Int64, Known: odometer.Valid}
		start := time.Date(j.Date.Year(), j.Date.Month(), 1, 0, 0, 0, 0, time.UTC)
		if n := len(e.Months); n == 0 || !e.Months[n-1].Start.Equal(start) {
			e.Months = append(e.Months, Month{Start: start})
		}
		m := &e.Months[len(e.Months)-1]
		where[j.Number] = place{len(e.Months) - 1, len(m.Jobs)}
		m.Jobs = append(m.Jobs, j)
		m.Spent += j.Spent
		m.Charged += j.Charged
		e.Count++
		e.Spent += j.Spent
		e.Charged += j.Charged
	}
	if err := rows.Err(); err != nil {
		return e, err
	}
	rows.Close()

	rows, err = r.db.QueryContext(ctx,
		`SELECT js.job_id, s.name FROM job_services js JOIN services s ON s.id = js.service_id
		ORDER BY js.job_id, js.position`)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var number int64
		var name string
		if err := rows.Scan(&number, &name); err != nil {
			return e, err
		}
		at, ok := where[number]
		if !ok {
			// A job saved after the first query. It is not on this list.
			continue
		}
		j := &e.Months[at.month].Jobs[at.job]
		j.Services = append(j.Services, name)
	}
	return e, rows.Err()
}

// CountJobs returns the number of jobs on every vehicle.
func (r *Records) CountJobs(ctx context.Context) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs").Scan(&n); err != nil {
		return 0, fmt.Errorf("records: count the jobs: %w", err)
	}
	return n, nil
}

// ErrNoVehiclePicked is the *Problem AddJobOnPicked returns when no vehicle
// is picked or the picked one does not exist.
var ErrNoVehiclePicked = &Problem{"Pick the vehicle the job was on."}

// AddJobOnPicked saves a new job on the vehicle picked on the form, whose ID
// is picked as sent, and returns the job's number. It returns
// ErrNoVehiclePicked when there is no such vehicle, and otherwise does what
// AddJob does.
func (r *Records) AddJobOnPicked(ctx context.Context, picked string, typed TypedJob) (int64, error) {
	id, err := strconv.ParseInt(picked, 10, 64)
	if err != nil {
		return 0, ErrNoVehiclePicked
	}
	number, err := r.AddJob(ctx, id, typed)
	if errors.Is(err, ErrNoVehicle) {
		return 0, ErrNoVehiclePicked
	}
	return number, err
}
