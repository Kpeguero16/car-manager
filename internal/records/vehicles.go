package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Vehicle is a vehicle the mechanic works on. Make, Model and Customer are
// required. Year, Plate and VIN may be empty.
type Vehicle struct {
	ID       int64
	Year     string
	Make     string
	Model    string
	Customer string
	Plate    string
	VIN      string
	// Archived and HasJobs are read from the database. Adding or editing a
	// vehicle leaves them as they are.
	Archived bool
	HasJobs  bool
}

// Name is the vehicle as the app names it: year, make and model.
func (v Vehicle) Name() string {
	return strings.Join(strings.Fields(v.Year+" "+v.Make+" "+v.Model), " ")
}

// Customer is the person a vehicle belongs to, known only as the name on
// that vehicle, with the vehicles under that name.
type Customer struct {
	Name     string
	Vehicles []Vehicle
}

// Archived reports whether every vehicle of the customer is archived.
func (c Customer) Archived() bool {
	for _, v := range c.Vehicles {
		if !v.Archived {
			return false
		}
	}
	return true
}

// Problem is a mistake on a form, with the message to show the mechanic.
type Problem struct{ Message string }

func (p *Problem) Error() string { return p.Message }

// ErrNoVehicle is returned for a vehicle that does not exist.
var ErrNoVehicle = errors.New("records: no such vehicle")

// ErrArchivedVehicle is the *Problem for a job on an archived vehicle.
var ErrArchivedVehicle = &Problem{"This vehicle is archived, so bring it back to log a job on it."}

// ErrArchivedJob is the *Problem for editing or deleting a job on an archived
// vehicle. Its jobs stay as they are until it is brought back.
var ErrArchivedJob = &Problem{"This job's vehicle is archived, so bring it back to change the job."}

// ErrVehicleHasJobs is the *Problem for deleting a vehicle that has jobs.
var ErrVehicleHasJobs = &Problem{"This vehicle has jobs, so it can't be deleted."}

var fourDigits = regexp.MustCompile(`^[1-9][0-9]{3}$`)

// tidy trims the spaces around every field and checks the vehicle. It
// returns a *Problem naming every required field left blank.
func tidy(v Vehicle) (Vehicle, error) {
	for _, f := range []*string{&v.Year, &v.Make, &v.Model, &v.Customer, &v.Plate, &v.VIN} {
		*f = strings.TrimSpace(*f)
	}
	var missing []string
	if v.Make == "" {
		missing = append(missing, "a make")
	}
	if v.Model == "" {
		missing = append(missing, "a model")
	}
	if v.Customer == "" {
		missing = append(missing, "a customer")
	}
	switch len(missing) {
	case 0:
	case 1:
		return v, &Problem{"The vehicle needs " + missing[0] + "."}
	default:
		last := len(missing) - 1
		return v, &Problem{"The vehicle needs " + strings.Join(missing[:last], ", ") + " and " + missing[last] + "."}
	}
	if v.Year != "" && !fourDigits.MatchString(v.Year) {
		return v, &Problem{"Type the year as four digits, like 2014, or leave it blank."}
	}
	return v, nil
}

// year is the year column's value: NULL for a blank year.
func year(v Vehicle) any {
	if v.Year == "" {
		return nil
	}
	n, _ := strconv.Atoi(v.Year) // tidy checked it is four digits
	return n
}

// AddVehicle saves a new vehicle and returns its ID. It returns a *Problem
// when a required field is blank or the year is not a year.
func (r *Records) AddVehicle(ctx context.Context, v Vehicle) (int64, error) {
	v, err := tidy(v)
	if err != nil {
		return 0, err
	}
	res, err := r.db.ExecContext(ctx,
		"INSERT INTO vehicles (year, make, model, customer, plate, vin) VALUES (?, ?, ?, ?, ?, ?)",
		year(v), v.Make, v.Model, v.Customer, v.Plate, v.VIN)
	if err != nil {
		return 0, fmt.Errorf("records: add a vehicle: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("records: add a vehicle: %w", err)
	}
	return id, nil
}

// EditVehicle replaces every field of the vehicle with v.ID. It returns a
// *Problem as AddVehicle does, and ErrNoVehicle when there is no such
// vehicle.
func (r *Records) EditVehicle(ctx context.Context, v Vehicle) error {
	v, err := tidy(v)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx,
		"UPDATE vehicles SET year = ?, make = ?, model = ?, customer = ?, plate = ?, vin = ? WHERE id = ?",
		year(v), v.Make, v.Model, v.Customer, v.Plate, v.VIN, v.ID)
	if err != nil {
		return fmt.Errorf("records: edit vehicle %d: %w", v.ID, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("records: edit vehicle %d: %w", v.ID, err)
	} else if n == 0 {
		return ErrNoVehicle
	}
	return nil
}

const vehicleColumns = "id, COALESCE(CAST(year AS TEXT), ''), make, model, customer, plate, vin, archived, " +
	"EXISTS (SELECT 1 FROM jobs WHERE jobs.vehicle_id = vehicles.id)"

type scanner interface{ Scan(dest ...any) error }

func scanVehicle(s scanner) (Vehicle, error) {
	var v Vehicle
	err := s.Scan(&v.ID, &v.Year, &v.Make, &v.Model, &v.Customer, &v.Plate, &v.VIN, &v.Archived, &v.HasJobs)
	return v, err
}

// Vehicle returns the vehicle with the given ID, or ErrNoVehicle.
func (r *Records) Vehicle(ctx context.Context, id int64) (Vehicle, error) {
	v, err := scanVehicle(r.db.QueryRowContext(ctx, "SELECT "+vehicleColumns+" FROM vehicles WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Vehicle{}, ErrNoVehicle
	}
	if err != nil {
		return Vehicle{}, fmt.Errorf("records: read vehicle %d: %w", id, err)
	}
	return v, nil
}

// ArchiveVehicle archives the vehicle. It returns ErrNoVehicle when there is
// no such vehicle.
func (r *Records) ArchiveVehicle(ctx context.Context, id int64) error {
	err := r.setArchived(ctx, id, true)
	if err != nil && !errors.Is(err, ErrNoVehicle) {
		return fmt.Errorf("records: archive vehicle %d: %w", id, err)
	}
	return err
}

// BringBackVehicle undoes ArchiveVehicle, so the vehicle takes jobs again.
// It returns ErrNoVehicle when there is no such vehicle.
func (r *Records) BringBackVehicle(ctx context.Context, id int64) error {
	err := r.setArchived(ctx, id, false)
	if err != nil && !errors.Is(err, ErrNoVehicle) {
		return fmt.Errorf("records: bring back vehicle %d: %w", id, err)
	}
	return err
}

func (r *Records) setArchived(ctx context.Context, id int64, archived bool) error {
	res, err := r.db.ExecContext(ctx, "UPDATE vehicles SET archived = ? WHERE id = ?", archived, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoVehicle
	}
	return nil
}

// DeleteVehicle deletes a vehicle that has no jobs. It returns
// ErrVehicleHasJobs when the vehicle has a job, and ErrNoVehicle when there is
// no such vehicle.
func (r *Records) DeleteVehicle(ctx context.Context, id int64) error {
	// One statement checks for jobs and deletes, so a job saved at the same
	// moment can't be left without its vehicle.
	res, err := r.db.ExecContext(ctx,
		"DELETE FROM vehicles WHERE id = ? AND NOT EXISTS (SELECT 1 FROM jobs WHERE vehicle_id = ?)", id, id)
	if err != nil {
		return fmt.Errorf("records: delete vehicle %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("records: delete vehicle %d: %w", id, err)
	} else if n == 1 {
		return nil
	}
	if _, err := r.Vehicle(ctx, id); err != nil {
		return err
	}
	return ErrVehicleHasJobs
}

// Customers returns every vehicle grouped by customer, archived ones
// included. Names that differ only by capital letters or spaces form one
// group, which shows the name on the earliest vehicle added. Groups are in alphabetical order,
// and the vehicles in each group are in the order they were added.
func (r *Records) Customers(ctx context.Context) ([]Customer, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+vehicleColumns+" FROM vehicles ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("records: list vehicles: %w", err)
	}
	defer rows.Close()
	var customers []Customer
	index := map[string]int{}
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, fmt.Errorf("records: list vehicles: %w", err)
		}
		key := customerKey(v.Customer)
		i, ok := index[key]
		if !ok {
			i = len(customers)
			index[key] = i
			customers = append(customers, Customer{Name: v.Customer})
		}
		customers[i].Vehicles = append(customers[i].Vehicles, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records: list vehicles: %w", err)
	}
	sort.SliceStable(customers, func(i, j int) bool {
		return customerKey(customers[i].Name) < customerKey(customers[j].Name)
	})
	return customers, nil
}

// customerKey is the part of a customer name that decides its group:
// capitals and spaces around or between words don't count, since the page
// shows a run of spaces as one.
func customerKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}
