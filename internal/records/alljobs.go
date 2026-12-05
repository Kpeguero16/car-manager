package records

import (
	"context"
	"fmt"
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
	jobs, err := r.readJobs(ctx, "")
	if err != nil {
		return e, err
	}
	for _, j := range jobs {
		start := time.Date(j.Date.Year(), j.Date.Month(), 1, 0, 0, 0, 0, time.UTC)
		if n := len(e.Months); n == 0 || !e.Months[n-1].Start.Equal(start) {
			e.Months = append(e.Months, Month{Start: start})
		}
		m := &e.Months[len(e.Months)-1]
		m.Jobs = append(m.Jobs, j)
		m.Spent += j.Spent
		m.Charged += j.Charged
		e.Count++
		e.Spent += j.Spent
		e.Charged += j.Charged
	}
	return e, nil
}

// CountJobs returns the number of jobs on every vehicle.
func (r *Records) CountJobs(ctx context.Context) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs").Scan(&n); err != nil {
		return 0, fmt.Errorf("records: count the jobs: %w", err)
	}
	return n, nil
}
