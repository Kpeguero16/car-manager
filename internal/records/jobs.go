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
	s, err := r.services(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("records: list services: %w", err)
	}
	return s, nil
}

// RemovedServices returns the services taken off the price list that jobs
// still use, in alphabetical order. Editing or deleting the last job with
// one deletes it. Adding one to a job brings it back with these amounts.
func (r *Records) RemovedServices(ctx context.Context) ([]Service, error) {
	s, err := r.services(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("records: list removed services: %w", err)
	}
	return s, nil
}

func (r *Records) services(ctx context.Context, removed bool) ([]Service, error) {
	hidden := 0
	if removed {
		hidden = 1
	}
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, charges_cents, parts_cents FROM services WHERE hidden = ? ORDER BY name COLLATE NOCASE, id", hidden)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var services []Service
	for rows.Next() {
		var s Service
		if err := rows.Scan(&s.ID, &s.Name, &s.Charges, &s.Parts); err != nil {
			return nil, err
		}
		services = append(services, s)
	}
	return services, rows.Err()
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
	// PartsReceipts is how many parts receipts the job has.
	PartsReceipts int
}

// Work is the job's services, joined with commas.
func (j Job) Work() string { return strings.Join(j.Services, ", ") }

// Profit is charged minus spent.
func (j Job) Profit() Cents { return j.Charged - j.Spent }

// Typed is the job as the job form holds it, for editing.
func (j Job) Typed() TypedJob {
	t := TypedJob{
		Date:     j.Date.Format(DateLayout),
		Services: j.Services,
		Spent:    j.Spent.Plain(),
		Charged:  j.Charged.Plain(),
		Note:     j.Note,
	}
	if j.Odometer.Known {
		t.Odometer = strconv.FormatInt(j.Odometer.Reading, 10)
	}
	return t
}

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

// ErrNoJob is returned for a job that does not exist.
var ErrNoJob = errors.New("records: no such job")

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
	if err := checkVehicleTakesJobs(ctx, tx, vehicleID); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO jobs (vehicle_id, date, odometer, spent_cents, charged_cents, note) VALUES (?, ?, ?, ?, ?, ?)",
		vehicleID, j.Date.Format(DateLayout), odometerColumn(j.Odometer), j.Spent, j.Charged, j.Note)
	if err != nil {
		return 0, err
	}
	number, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := putServices(ctx, tx, number, j); err != nil {
		return 0, err
	}
	return number, tx.Commit()
}

// EditJob replaces every field of the job with the given number, and moves
// it to the vehicle with vehicleID. The job keeps its number. Its services
// follow the rules of AddJob, except that a removed service the job already
// had stays removed. A removed service that no job uses any more is deleted.
// EditJob returns a *Problem for a mistake on the form, ErrArchivedJob for a
// job on an archived vehicle, ErrArchivedVehicle for a move to one, ErrNoJob
// when there is no such job and ErrNoVehicle when there is no such vehicle.
func (r *Records) EditJob(ctx context.Context, number, vehicleID int64, typed TypedJob) error {
	j, err := checkJob(typed)
	if err != nil {
		return err
	}
	err = r.editJob(ctx, number, vehicleID, j)
	if err != nil && !errors.Is(err, ErrNoVehicle) && !errors.Is(err, ErrNoJob) &&
		!errors.Is(err, ErrArchivedJob) && !errors.Is(err, ErrArchivedVehicle) {
		return fmt.Errorf("records: edit job %d: %w", number, err)
	}
	return err
}

func (r *Records) editJob(ctx context.Context, number, vehicleID int64, j Job) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkJobTakesChanges(ctx, tx, number); err != nil {
		return err
	}
	if err := checkVehicleTakesJobs(ctx, tx, vehicleID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		"UPDATE jobs SET vehicle_id = ?, date = ?, odometer = ?, spent_cents = ?, charged_cents = ?, note = ? WHERE id = ?",
		vehicleID, j.Date.Format(DateLayout), odometerColumn(j.Odometer), j.Spent, j.Charged, j.Note, number)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoJob
	}
	if err := putServices(ctx, tx, number, j); err != nil {
		return err
	}
	if err := dropUnusedRemoved(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteJob deletes the job with the given number and its parts receipts,
// then their files. Its number is never used again. A removed service that
// no job uses any more is deleted too. It returns ErrArchivedJob for a job on
// an archived vehicle and ErrNoJob when there is no such job.
func (r *Records) DeleteJob(ctx context.Context, number int64) error {
	r.partsReceiptChanges.RLock()
	defer r.partsReceiptChanges.RUnlock()
	files, err := r.deleteJob(ctx, number)
	if err != nil {
		if !errors.Is(err, ErrNoJob) && !errors.Is(err, ErrArchivedJob) {
			err = fmt.Errorf("records: delete job %d: %w", number, err)
		}
		return err
	}
	r.removeFiles(files...)
	return nil
}

func (r *Records) deleteJob(ctx context.Context, number int64) ([]string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := checkJobTakesChanges(ctx, tx, number); err != nil {
		return nil, err
	}
	files, err := partsReceiptFiles(ctx, tx, number)
	if err != nil {
		return nil, err
	}
	// The job's parts receipts go with it, as their foreign key cascades.
	res, err := tx.ExecContext(ctx, "DELETE FROM jobs WHERE id = ?", number)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrNoJob
	}
	if err := dropUnusedRemoved(ctx, tx); err != nil {
		return nil, err
	}
	return files, tx.Commit()
}

// dropUnusedRemoved deletes the removed services that no job uses any more.
// They were kept only for those jobs, as removing a service that no job uses
// deletes it.
func dropUnusedRemoved(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx,
		"DELETE FROM services WHERE hidden = 1 AND NOT EXISTS (SELECT 1 FROM job_services WHERE service_id = services.id)")
	return err
}

// checkJobTakesChanges returns ErrArchivedJob when the job with the given
// number is on an archived vehicle. A job that does not exist is left for
// the caller to find.
func checkJobTakesChanges(ctx context.Context, tx *sql.Tx, number int64) error {
	var archived bool
	err := tx.QueryRowContext(ctx,
		"SELECT v.archived FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id WHERE j.id = ?", number).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if archived {
		return ErrArchivedJob
	}
	return nil
}

// checkVehicleTakesJobs returns ErrNoVehicle unless there is a vehicle with
// the given ID, and ErrArchivedVehicle when it is archived.
func checkVehicleTakesJobs(ctx context.Context, tx *sql.Tx, vehicleID int64) error {
	var found int
	var archived bool
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(MAX(archived), 0) FROM vehicles WHERE id = ?", vehicleID).Scan(&found, &archived); err != nil {
		return err
	}
	if found == 0 {
		return ErrNoVehicle
	}
	if archived {
		return ErrArchivedVehicle
	}
	return nil
}

// odometerColumn is the odometer column's value: NULL for a blank reading.
func odometerColumn(o Odometer) any {
	if !o.Known {
		return nil
	}
	return o.Reading
}

// putServices gives the job with the given number the services of j, in
// order, in place of any it had. A new service joins the price list, with
// the job's amounts when it is the only service and at zero otherwise. A
// removed service comes back on the price list with its old amounts when it
// is added to the job. Saving a job that already had it doesn't count as
// typing its name, so it stays removed.
func putServices(ctx context.Context, tx *sql.Tx, number int64, j Job) error {
	charges, parts := Cents(0), Cents(0)
	if len(j.Services) == 1 {
		charges, parts = j.Charged, j.Spent
	}
	ids := make([]int64, len(j.Services))
	for i, name := range j.Services {
		// A new service is added. A known one keeps its name and amounts,
		// and a removed one comes back unless the job already had it. The
		// job's old services are still in job_services, as they are
		// replaced only below. Either way RETURNING gives its id.
		err := tx.QueryRowContext(ctx,
			`INSERT INTO services (name, charges_cents, parts_cents) VALUES (?, ?, ?)
			ON CONFLICT (name COLLATE NOCASE) DO UPDATE
			SET hidden = hidden AND id IN (SELECT service_id FROM job_services WHERE job_id = ?)
			RETURNING id`,
			name, charges, parts, number).Scan(&ids[i])
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM job_services WHERE job_id = ?", number); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_services (job_id, position, service_id) VALUES (?, ?, ?)", number, i, id); err != nil {
			return err
		}
	}
	return nil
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
	jobs, err := r.readJobs(ctx, "WHERE j.vehicle_id = ?", vehicleID)
	if err != nil {
		return JobList{}, fmt.Errorf("records: list the jobs on vehicle %d: %w", vehicleID, err)
	}
	var l JobList
	for _, j := range jobs {
		l.Jobs = append(l.Jobs, j.Job)
		l.Spent += j.Spent
		l.Charged += j.Charged
		if j.Odometer.Known && (!l.Odometer.Known || j.Odometer.Reading > l.Odometer.Reading) {
			l.Odometer = j.Odometer
		}
	}
	return l, nil
}

// Job returns the job with the given number and its vehicle, or ErrNoJob.
func (r *Records) Job(ctx context.Context, number int64) (VehicleJob, error) {
	jobs, err := r.readJobs(ctx, "WHERE j.id = ?", number)
	if err != nil {
		return VehicleJob{}, fmt.Errorf("records: read job %d: %w", number, err)
	}
	if len(jobs) == 0 {
		return VehicleJob{}, ErrNoJob
	}
	return jobs[0], nil
}

// readJobs returns the jobs that where picks, with their vehicles and
// services, newest first. Jobs on the same date are in the reverse of the
// order they were saved. It reads them in one query, so a job saved at the
// same moment is either listed whole or not at all.
func (r *Records) readJobs(ctx context.Context, where string, args ...any) ([]VehicleJob, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT j.id, j.date, j.odometer, j.spent_cents, j.charged_cents, j.note,
			(SELECT COUNT(*) FROM parts_receipts pr WHERE pr.job_id = j.id),
			v.id, COALESCE(CAST(v.year AS TEXT), ''), v.make, v.model, v.customer, v.plate, v.vin, v.archived, s.name
		FROM jobs j JOIN vehicles v ON v.id = j.vehicle_id
		JOIN job_services js ON js.job_id = j.id JOIN services s ON s.id = js.service_id
		`+where+`
		ORDER BY j.date DESC, j.id DESC, js.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []VehicleJob
	for rows.Next() {
		var j VehicleJob
		var date, service string
		var odometer sql.NullInt64
		v := &j.Vehicle
		if err := rows.Scan(&j.Number, &date, &odometer, &j.Spent, &j.Charged, &j.Note, &j.PartsReceipts,
			&v.ID, &v.Year, &v.Make, &v.Model, &v.Customer, &v.Plate, &v.VIN, &v.Archived, &service); err != nil {
			return nil, err
		}
		// The vehicle has at least this job.
		v.HasJobs = true
		// A job has a row for each of its services, one after another.
		if n := len(jobs); n > 0 && jobs[n-1].Number == j.Number {
			jobs[n-1].Services = append(jobs[n-1].Services, service)
			continue
		}
		if j.Date, err = time.Parse(DateLayout, date); err != nil {
			return nil, err
		}
		j.Odometer = Odometer{Reading: odometer.Int64, Known: odometer.Valid}
		j.Services = []string{service}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
