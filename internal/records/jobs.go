package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Cents is an amount of money in whole cents.
type Cents int64

// String shows the amount with a dollar sign, thousands commas and two
// decimals, like $1,234.50. A negative amount starts with a minus sign.
func (c Cents) String() string {
	sign := ""
	if c < 0 {
		sign, c = "−", -c
	}
	return fmt.Sprintf("%s$%s.%02d", sign, thousands(int64(c)/100), int64(c)%100)
}

// Signed shows the amount as String does, with a plus sign when it is above
// zero. Profit is shown this way.
func (c Cents) Signed() string {
	if c > 0 {
		return "+" + c.String()
	}
	return c.String()
}

// Plain is the amount as a form field holds it: digits and two decimals,
// like 1234.50.
func (c Cents) Plain() string { return fmt.Sprintf("%d.%02d", int64(c)/100, int64(c)%100) }

// thousands writes n with a comma between each group of three digits.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// An amount as typed, once the dollar sign, commas and spaces are gone: a
// sign, whole dollars and anything after the decimal point.
var amountPattern = regexp.MustCompile(`^([-−]?)([0-9]*)(?:\.([0-9]*))?$`)

// An amount with commas, once the dollar sign and spaces are gone. Each comma
// sits before a group of three digits, and none comes after the decimal point.
var thousandsPattern = regexp.MustCompile(`^[-−]?[0-9]{1,3}(,[0-9]{3})+(\.[0-9]*)?$`)

// parseAmount reads an amount the mechanic typed in the field that what
// names, such as "spent". A blank is zero.
func parseAmount(what, typed string) (Cents, error) {
	s := strings.NewReplacer("$", "", " ", "").Replace(typed)
	if strings.Contains(s, ",") {
		// A comma anywhere else is likely a typo for the decimal point, and
		// dropping it would save an amount 100 times too big.
		if !thousandsPattern.MatchString(s) {
			return 0, &Problem{"The amount " + what + " has a comma in the wrong place. Use commas only between thousands, like 1,234.50."}
		}
		s = strings.ReplaceAll(s, ",", "")
	}
	if s == "" {
		return 0, nil
	}
	m := amountPattern.FindStringSubmatch(s)
	// Nine digits of dollars is more than any job, and keeps every total
	// far from overflowing.
	if m == nil || m[2]+m[3] == "" || len(m[2]) > 9 {
		return 0, &Problem{"Type the amount " + what + " in dollars, like 41.37, or leave it blank."}
	}
	if m[1] != "" {
		return 0, &Problem{"The amount " + what + " can't be negative."}
	}
	if len(m[3]) > 2 {
		return 0, &Problem{"The amount " + what + " can have at most two decimals, like 41.37."}
	}
	dollars, _ := strconv.ParseInt("0"+m[2], 10, 64)
	cents, _ := strconv.ParseInt((m[3] + "00")[:2], 10, 64)
	return Cents(dollars*100 + cents), nil
}

// Odometer is a reading on a job, which may be blank.
type Odometer struct {
	Reading int64
	Known   bool
}

// String shows the reading with thousands commas, or nothing when it is
// blank.
func (o Odometer) String() string {
	if !o.Known {
		return ""
	}
	return thousands(o.Reading)
}

var odometerPattern = regexp.MustCompile(`^[0-9]{1,9}$`)

func parseOdometer(typed string) (Odometer, error) {
	s := strings.NewReplacer(",", "", " ", "").Replace(typed)
	if s == "" {
		return Odometer{}, nil
	}
	if !odometerPattern.MatchString(s) {
		return Odometer{}, &Problem{"Type the odometer as a whole number, like 84250, or leave it blank."}
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return Odometer{Reading: n, Known: true}, nil
}

// Service is a kind of work on the price list.
type Service struct {
	ID      int64
	Name    string
	Charges Cents // what he charges for it
	Parts   Cents // what its parts usually cost
}

// Services returns the price list in alphabetical order. Removed services
// are left out.
func (r *Records) Services(ctx context.Context) ([]Service, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, charges_cents, parts_cents FROM services WHERE hidden = 0 ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return nil, fmt.Errorf("records: list services: %w", err)
	}
	defer rows.Close()
	var services []Service
	for rows.Next() {
		var s Service
		if err := rows.Scan(&s.ID, &s.Name, &s.Charges, &s.Parts); err != nil {
			return nil, fmt.Errorf("records: list services: %w", err)
		}
		services = append(services, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records: list services: %w", err)
	}
	return services, nil
}

// TypedJob is the job form as the mechanic filled it in. Services are names,
// in the order he added them.
type TypedJob struct {
	Date     string
	Services []string
	Odometer string
	Spent    string
	Charged  string
	Note     string
}

// Job is one saved job.
type Job struct {
	Number   int64
	Date     time.Time
	Services []string
	Odometer Odometer
	Spent    Cents
	Charged  Cents
	Note     string
}

// Work is the job's services, joined with commas.
func (j Job) Work() string { return strings.Join(j.Services, ", ") }

// Profit is charged minus spent.
func (j Job) Profit() Cents { return j.Charged - j.Spent }

// DateLayout is how a job's date is typed and stored: year, month and day.
const DateLayout = "2006-01-02"

// checkJob reads the typed job. It returns a *Problem for the first mistake
// it finds, in the form's order.
func checkJob(typed TypedJob) (Job, error) {
	var j Job
	var err error
	j.Date, err = time.Parse(DateLayout, strings.TrimSpace(typed.Date))
	if err != nil {
		return j, &Problem{"Type the date as year, month and day, like 2026-11-21."}
	}
	seen := map[string]bool{}
	for _, name := range typed.Services {
		name = strings.Join(strings.Fields(name), " ")
		if key := strings.ToLower(name); name != "" && !seen[key] {
			seen[key] = true
			j.Services = append(j.Services, name)
		}
	}
	if len(j.Services) == 0 {
		return j, &Problem{"The job needs at least one service."}
	}
	if j.Odometer, err = parseOdometer(typed.Odometer); err != nil {
		return j, err
	}
	if j.Spent, err = parseAmount("spent", typed.Spent); err != nil {
		return j, err
	}
	if j.Charged, err = parseAmount("charged", typed.Charged); err != nil {
		return j, err
	}
	j.Note = strings.TrimSpace(typed.Note)
	return j, nil
}

// AddJob saves a new job on the vehicle and returns the job's number. A
// service that is not on the price list joins it. When it is the job's only
// service it takes the job's amounts, and otherwise it starts at zero. A
// removed service comes back with its old amounts. AddJob
// returns a *Problem for a mistake on the form, ErrArchivedVehicle for an
// archived vehicle, and ErrNoVehicle when there is no such vehicle.
func (r *Records) AddJob(ctx context.Context, vehicleID int64, typed TypedJob) (int64, error) {
	j, err := checkJob(typed)
	if err != nil {
		return 0, err
	}
	number, err := r.addJob(ctx, vehicleID, j)
	if err != nil && !errors.Is(err, ErrNoVehicle) && !errors.Is(err, ErrArchivedVehicle) {
		return 0, fmt.Errorf("records: add a job to vehicle %d: %w", vehicleID, err)
	}
	return number, err
}

func (r *Records) addJob(ctx context.Context, vehicleID int64, j Job) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var found, archived int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(MAX(archived), 0) FROM vehicles WHERE id = ?", vehicleID).Scan(&found, &archived); err != nil {
		return 0, err
	}
	if found == 0 {
		return 0, ErrNoVehicle
	}
	if archived == 1 {
		return 0, ErrArchivedVehicle
	}
	var odometer any
	if j.Odometer.Known {
		odometer = j.Odometer.Reading
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO jobs (vehicle_id, date, odometer, spent_cents, charged_cents, note) VALUES (?, ?, ?, ?, ?, ?)",
		vehicleID, j.Date.Format(DateLayout), odometer, j.Spent, j.Charged, j.Note)
	if err != nil {
		return 0, err
	}
	number, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	charges, parts := Cents(0), Cents(0)
	if len(j.Services) == 1 {
		charges, parts = j.Charged, j.Spent
	}
	for i, name := range j.Services {
		// A new service is added. A known one keeps its name and amounts,
		// and comes back on the price list if it was removed. Either way
		// RETURNING gives its id.
		var id int64
		err := tx.QueryRowContext(ctx,
			`INSERT INTO services (name, charges_cents, parts_cents) VALUES (?, ?, ?)
			ON CONFLICT (name COLLATE NOCASE) DO UPDATE SET hidden = 0 RETURNING id`,
			name, charges, parts).Scan(&id)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_services (job_id, position, service_id) VALUES (?, ?, ?)", number, i, id); err != nil {
			return 0, err
		}
	}
	return number, tx.Commit()
}

// JobList is a vehicle's jobs, newest first, with their totals.
type JobList struct {
	Jobs    []Job
	Spent   Cents
	Charged Cents
	// Odometer is the vehicle's latest reading: the highest on its jobs.
	Odometer Odometer
}

// Profit is charged minus spent over every job in the list.
func (l JobList) Profit() Cents { return l.Charged - l.Spent }

// JobsOf returns the vehicle's jobs, newest first. Jobs on the same date are
// in the reverse of the order they were saved.
func (r *Records) JobsOf(ctx context.Context, vehicleID int64) (JobList, error) {
	l, err := r.jobsOf(ctx, vehicleID)
	if err != nil {
		return JobList{}, fmt.Errorf("records: list the jobs on vehicle %d: %w", vehicleID, err)
	}
	return l, nil
}

func (r *Records) jobsOf(ctx context.Context, vehicleID int64) (JobList, error) {
	var l JobList
	rows, err := r.db.QueryContext(ctx,
		"SELECT id, date, odometer, spent_cents, charged_cents, note FROM jobs WHERE vehicle_id = ? ORDER BY date DESC, id DESC",
		vehicleID)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	index := map[int64]int{}
	for rows.Next() {
		var j Job
		var date string
		var odometer sql.NullInt64
		if err := rows.Scan(&j.Number, &date, &odometer, &j.Spent, &j.Charged, &j.Note); err != nil {
			return l, err
		}
		if j.Date, err = time.Parse(DateLayout, date); err != nil {
			return l, err
		}
		j.Odometer = Odometer{Reading: odometer.Int64, Known: odometer.Valid}
		index[j.Number] = len(l.Jobs)
		l.Jobs = append(l.Jobs, j)
		l.Spent += j.Spent
		l.Charged += j.Charged
		if j.Odometer.Known && (!l.Odometer.Known || j.Odometer.Reading > l.Odometer.Reading) {
			l.Odometer = j.Odometer
		}
	}
	if err := rows.Err(); err != nil {
		return l, err
	}
	rows.Close()

	rows, err = r.db.QueryContext(ctx,
		`SELECT js.job_id, s.name FROM job_services js
		JOIN jobs j ON j.id = js.job_id JOIN services s ON s.id = js.service_id
		WHERE j.vehicle_id = ? ORDER BY js.job_id, js.position`,
		vehicleID)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	for rows.Next() {
		var number int64
		var name string
		if err := rows.Scan(&number, &name); err != nil {
			return l, err
		}
		j := &l.Jobs[index[number]]
		j.Services = append(j.Services, name)
	}
	return l, rows.Err()
}
