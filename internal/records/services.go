package records

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrNoService is returned for a service that does not exist or was removed.
var ErrNoService = errors.New("records: no such service")

// TypedService is a row of the Prices tab as the mechanic filled it in.
type TypedService struct {
	Name     string
	Charges  string
	Parts    string
	Reminder string
}

// ListedService is a service on the price list with its reminder.
type ListedService struct {
	Service
	// Reminder is the number of months after which a vehicle that had the
	// service is due, or 0 for none.
	Reminder int
}

// checkService reads the typed service. It returns a *Problem for the first
// mistake it finds, in the row's order.
func checkService(typed TypedService) (ListedService, error) {
	var s ListedService
	var err error
	s.Name = strings.Join(strings.Fields(typed.Name), " ")
	if s.Name == "" {
		return s, &Problem{"The service needs a name."}
	}
	if s.Charges, err = parseAmount("you charge", typed.Charges); err != nil {
		return s, err
	}
	if s.Parts, err = parseAmount("the parts usually cost", typed.Parts); err != nil {
		return s, err
	}
	if months := strings.TrimSpace(typed.Reminder); months != "" {
		s.Reminder, err = strconv.Atoi(months)
		if err != nil || s.Reminder < 1 || s.Reminder > 999 {
			return s, &Problem{"Type the reminder as a whole number of months from 1 to 999, like 6, or leave it blank."}
		}
	}
	return s, nil
}

// sameName finds the service whose name matches name, capital letters
// ignored, other than the service with id except. It returns ok false when
// there is none.
func sameName(ctx context.Context, tx *sql.Tx, name string, except int64) (s Service, hidden, ok bool, err error) {
	err = tx.QueryRowContext(ctx,
		"SELECT id, name, hidden FROM services WHERE name = ? COLLATE NOCASE AND id != ?", name, except).
		Scan(&s.ID, &s.Name, &hidden)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, false, nil
	}
	return s, hidden, err == nil, err
}

// AddService puts a new service on the price list and returns its ID. When
// the name is a removed service's, that service comes back with its old
// amounts and reminder, and back is true. It returns a *Problem for a
// mistake in the row or a name already on the list, capital letters ignored.
func (r *Records) AddService(ctx context.Context, typed TypedService) (id int64, back bool, err error) {
	s, err := checkService(typed)
	if err != nil {
		return 0, false, err
	}
	id, back, err = r.addService(ctx, s)
	var problem *Problem
	if err != nil && !errors.As(err, &problem) {
		return 0, false, fmt.Errorf("records: add service %q: %w", s.Name, err)
	}
	return id, back, err
}

func (r *Records) addService(ctx context.Context, s ListedService) (int64, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	old, hidden, ok, err := sameName(ctx, tx, s.Name, 0)
	if err != nil {
		return 0, false, err
	}
	if ok && !hidden {
		return 0, false, &Problem{old.Name + " is already on the price list."}
	}
	if ok {
		if _, err := tx.ExecContext(ctx, "UPDATE services SET hidden = 0 WHERE id = ?", old.ID); err != nil {
			return 0, false, err
		}
		return old.ID, true, tx.Commit()
	}
	// Another browser may have added the name since the check, so a
	// conflict here is the same mistake.
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO services (name, charges_cents, parts_cents, reminder_months) VALUES (?, ?, ?, ?)
		ON CONFLICT (name COLLATE NOCASE) DO NOTHING RETURNING id`,
		s.Name, s.Charges, s.Parts, reminderColumn(s.Reminder)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, &Problem{s.Name + " is already on the price list."}
	}
	if err != nil {
		return 0, false, err
	}
	return id, false, tx.Commit()
}

// EditService replaces the name, amounts and reminder of the service with the
// given ID. Jobs show the new name, and keep the amounts they were saved
// with. It returns a *Problem as AddService does, and ErrNoService when there
// is no such service on the price list.
func (r *Records) EditService(ctx context.Context, id int64, typed TypedService) error {
	s, err := checkService(typed)
	if err != nil {
		return err
	}
	err = r.editService(ctx, id, s)
	var problem *Problem
	if err != nil && !errors.As(err, &problem) && !errors.Is(err, ErrNoService) {
		return fmt.Errorf("records: edit service %d: %w", id, err)
	}
	return err
}

func (r *Records) editService(ctx context.Context, id int64, s ListedService) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := listed(ctx, tx, id); err != nil {
		return err
	}
	old, hidden, ok, err := sameName(ctx, tx, s.Name, id)
	if err != nil {
		return err
	}
	if ok && !hidden {
		return &Problem{old.Name + " is already on the price list."}
	}
	if ok {
		return &Problem{"You removed a service called " + old.Name + ". Add it as a new service to bring it back."}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE services SET name = ?, charges_cents = ?, parts_cents = ?, reminder_months = ? WHERE id = ?",
		s.Name, s.Charges, s.Parts, reminderColumn(s.Reminder), id); err != nil {
		return err
	}
	return tx.Commit()
}

// reminderColumn is the reminder_months column's value: NULL for no
// reminder.
func reminderColumn(months int) any {
	if months == 0 {
		return nil
	}
	return months
}

// PriceList returns the services on the price list with their reminders, in
// alphabetical order. Removed services are left out.
func (r *Records) PriceList(ctx context.Context) ([]ListedService, error) {
	list, err := r.priceList(ctx)
	if err != nil {
		return nil, fmt.Errorf("records: read the price list: %w", err)
	}
	return list, nil
}

func (r *Records) priceList(ctx context.Context) ([]ListedService, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT id, name, charges_cents, parts_cents, COALESCE(reminder_months, 0) FROM services WHERE hidden = 0 ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []ListedService
	for rows.Next() {
		var s ListedService
		if err := rows.Scan(&s.ID, &s.Name, &s.Charges, &s.Parts, &s.Reminder); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

// listed returns ErrNoService unless the service with the given ID is on the
// price list.
func listed(ctx context.Context, tx *sql.Tx, id int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE id = ? AND hidden = 0", id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNoService
	}
	return nil
}

// RemoveService takes the service off the price list. A service that no job
// uses is deleted. One that jobs use is hidden, and those jobs keep it. It
// returns ErrNoService when there is no such service on the price list.
func (r *Records) RemoveService(ctx context.Context, id int64) error {
	err := r.removeService(ctx, id)
	if err != nil && !errors.Is(err, ErrNoService) {
		return fmt.Errorf("records: remove service %d: %w", id, err)
	}
	return err
}

func (r *Records) removeService(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := listed(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE services SET hidden = 1 WHERE id = ? AND EXISTS (SELECT 1 FROM job_services WHERE service_id = ?)`, id, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM services WHERE id = ? AND hidden = 0", id); err != nil {
		return err
	}
	return tx.Commit()
}
