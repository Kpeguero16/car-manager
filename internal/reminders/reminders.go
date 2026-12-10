// Package reminders applies the reminder rule: given when each vehicle last
// had each service, with the price list's reminders, and today's date, it
// says what each vehicle is due for and since when.
package reminders

import (
	"time"

	"garage/internal/records"
)

// Due is a service a vehicle is due for.
type Due struct {
	Service string // the service's name
	// Months is how many whole calendar months ago the vehicle last had
	// the service.
	Months int
}

// DueOn returns what each vehicle is due for on the day of now, in now's time
// zone, by vehicle ID. last is when each vehicle last had each service, as
// records.LastHad reads it, and each vehicle's services keep last's order. A
// vehicle due for nothing is left out.
func DueOn(last []records.LastHad, now time.Time) map[int64][]Due {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC) // as job dates are read
	due := map[int64][]Due{}
	for _, l := range last {
		if s, ok := dueFor(l, today); ok {
			due[l.VehicleID] = append(due[l.VehicleID], s)
		}
	}
	return due
}

// dueFor applies the reminder rule on the day today. The vehicle is due for
// the service when the service has a reminder and is not hidden, the vehicle
// is not archived, and today is on or after the date of the latest job with
// the service plus the reminder's months. That the vehicle had the service
// at all is given.
func dueFor(l records.LastHad, today time.Time) (Due, bool) {
	if l.Reminder == 0 || l.Hidden || l.Archived || today.Before(addMonths(l.Date, l.Reminder)) {
		return Due{}, false
	}
	return Due{Service: l.Service, Months: monthsSince(l.Date, today)}, true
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
