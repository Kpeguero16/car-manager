package records

import (
	"context"
	"fmt"
	"time"
)

// LastHad is when one vehicle last had one service, with what the reminder
// rule needs to know about the two.
type LastHad struct {
	Vehicle  int64
	Archived bool   // the vehicle is archived
	Service  string // the service's name
	Reminder int    // the service's reminder in months, or 0 for none
	Hidden   bool   // the service was taken off the price list
	// Date is the date of the vehicle's latest job with the service.
	Date time.Time
}

// LastHad returns, for each vehicle and each service it has had, the date of
// its latest job with that service, in alphabetical order of the service's
// name. It reads them all in one query, for the reminders package to apply
// the reminder rule to.
func (r *Records) LastHad(ctx context.Context) ([]LastHad, error) {
	all, err := r.readLastHad(ctx)
	if err != nil {
		return nil, fmt.Errorf("records: read when vehicles last had each service: %w", err)
	}
	return all, nil
}

func (r *Records) readLastHad(ctx context.Context) ([]LastHad, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT v.id, v.archived, s.name, COALESCE(s.reminder_months, 0), s.hidden, MAX(j.date)
		FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id
		JOIN job_services js ON js.job_id = j.id JOIN services s ON s.id = js.service_id
		GROUP BY v.id, s.id
		ORDER BY s.name COLLATE NOCASE, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []LastHad
	for rows.Next() {
		var l LastHad
		var date string
		if err := rows.Scan(&l.Vehicle, &l.Archived, &l.Service, &l.Reminder, &l.Hidden, &date); err != nil {
			return nil, err
		}
		if l.Date, err = time.Parse(DateLayout, date); err != nil {
			return nil, err
		}
		all = append(all, l)
	}
	return all, rows.Err()
}
