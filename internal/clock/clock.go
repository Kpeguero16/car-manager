// Package clock is the app's one source of the current time, so that tests
// can set it.
package clock

import (
	"slices"
	"sync"
	"time"
)

// Clock tells the current time.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f after d and returns a function that cancels a pending call.
	AfterFunc(d time.Duration, f func()) func()
}

// System is the computer's clock.
type System struct{}

// Now returns the computer's current time.
func (System) Now() time.Time { return time.Now() }

func (System) AfterFunc(d time.Duration, f func()) func() {
	timer := time.AfterFunc(d, f)
	return func() { timer.Stop() }
}

type alarm struct {
	at  time.Time
	run func()
}

// Manual is a clock that stands still until a test moves it with Advance.
type Manual struct {
	mu     sync.Mutex
	now    time.Time
	alarms []*alarm
}

// NewManual returns a clock stopped at t.
func NewManual(t time.Time) *Manual { return &Manual{now: t} }

// Now returns the clock's current time.
func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

// Advance moves the clock by d. A negative d moves it back.
func (m *Manual) Advance(d time.Duration) {
	m.mu.Lock()
	m.now = m.now.Add(d)
	var due []*alarm
	pending := m.alarms[:0]
	for _, a := range m.alarms {
		if a.at.After(m.now) {
			pending = append(pending, a)
		} else {
			due = append(due, a)
		}
	}
	clear(m.alarms[len(pending):])
	m.alarms = pending
	m.mu.Unlock()
	for _, a := range due {
		a.run()
	}
}

// AfterFunc schedules f to run when Advance reaches its due time.
func (m *Manual) AfterFunc(d time.Duration, f func()) func() {
	m.mu.Lock()
	a := &alarm{at: m.now.Add(d), run: f}
	m.alarms = append(m.alarms, a)
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if i := slices.Index(m.alarms, a); i >= 0 {
			m.alarms = slices.Delete(m.alarms, i, i+1)
		}
	}
}
