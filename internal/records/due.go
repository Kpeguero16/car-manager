package records

import (
	"context"
	"fmt"
	"time"
)

// Due is a service a vehicle is due for.
type Due struct {
	Service string // the service's name
	// Months is how many whole calendar months ago the vehicle last had
	// the service.
	Months int
}

// lastHad is when one vehicle last had one service, with what the reminder
// rule needs to know about the two.
type lastHad struct {
	vehicle  int64
	archived bool   // the vehicle is archived
	service  string // the service's name
	reminder int    // the service's reminder in months, or 0 for none
	hidden   bool   // the service was taken off the price list
	// date is the date of the vehicle's latest job with the service.
	date time.Time
}

// due applies the reminder rule on the day today. The vehicle is due for the
// service when the service has a reminder and is not hidden, the vehicle is
// not archived, and today is on or after the date of the latest job with the
// service plus the reminder's months. That the vehicle had the service at
// all is given.
func (l lastHad) due(today time.Time) (Due, bool) {
	if l.reminder == 0 || l.hidden || l.archived || today.Before(addMonths(l.date, l.reminder)) {
		return Due{}, false
	}
	return Due{Service: l.service, Months: monthsSince(l.date, today)}, true
}

// addMonths adds n calendar months to the date d. When the target month has
// no such day, it gives that month's last day, so August 31 plus six months
// is the last day of February.
func addMonths(d time.Time, n int) time.Time {
	y, m, day := d.Date()
	// Day 0 of the month after the target month is the target's last day.
	last := time.Date(y, m+time.Month(n)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(y, m+time.Month(n), min(day, last), 0, 0, 0, 0, time.UTC)
}

// monthsSince counts the whole calendar months from the date from to the
// date to: the most months that can be added to from without passing to.
func monthsSince(from, to time.Time) int {
	n := (to.Year()-from.Year())*12 + int(to.Month()-from.Month())
	if addMonths(from, n).After(to) {
		n--
	}
	return n
}

// Due returns what each vehicle is due for on the day of now, in now's time
// zone, by vehicle ID. Each vehicle's services are in alphabetical order. A
// vehicle due for nothing is left out.
func (r *Records) Due(ctx context.Context, now time.Time) (map[int64][]Due, error) {
	all, err := r.readLastHad(ctx)
	if err != nil {
		return nil, fmt.Errorf("records: read what vehicles are due for: %w", err)
	}
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC) // as job dates are read
	due := map[int64][]Due{}
	for _, l := range all {
		if s, ok := l.due(today); ok {
			due[l.vehicle] = append(due[l.vehicle], s)
		}
	}
	return due, nil
}

// readLastHad reads, for each vehicle and each service it has had, the date of
// its latest job with that service.
func (r *Records) readLastHad(ctx context.Context) ([]lastHad, error) {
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
	var all []lastHad
	for rows.Next() {
		var l lastHad
		var date string
		if err := rows.Scan(&l.vehicle, &l.archived, &l.service, &l.reminder, &l.hidden, &date); err != nil {
			return nil, err
		}
		if l.date, err = time.Parse(DateLayout, date); err != nil {
			return nil, err
		}
		all = append(all, l)
	}
	return all, rows.Err()
}
