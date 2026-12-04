// Package signin holds the password, the first-run setup and the sessions.
package signin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"garage/internal/clock"
	"garage/internal/records"
)

const (
	// SessionLength is how long a session lasts from sign-in.
	SessionLength = 30 * 24 * time.Hour
	// MinPasswordLength is the fewest characters a password may have.
	MinPasswordLength = 8

	// After FreeGuesses wrong passwords in a row, each further guess waits
	// FirstWait, and each wrong guess after that doubles the wait, up to
	// LongestWait.
	FreeGuesses = 5
	FirstWait   = time.Minute
	LongestWait = 15 * time.Minute
)

// Problem is a mistake on a form, with the message to show the mechanic.
type Problem struct{ Message string }

func (p *Problem) Error() string { return p.Message }

// Messages the mechanic sees.
var (
	ErrShortPassword   = &Problem{fmt.Sprintf("The password needs at least %d characters.", MinPasswordLength)}
	ErrPasswordsDiffer = &Problem{"The two passwords don't match."}
	ErrNoName          = &Problem{"Type the name that goes on your printouts."}
	ErrWrongPassword   = &Problem{"That password is wrong."}
	ErrWrongCurrent    = &Problem{"The current password is wrong."}
	ErrAlreadySetUp    = errors.New("signin: the app is already set up")
)

// WaitError is returned for a password typed while wrong guesses are slowed
// down. The password was not checked.
type WaitError struct{ Wait time.Duration }

func (e *WaitError) Error() string {
	minutes := int((e.Wait + time.Minute - 1) / time.Minute)
	if minutes == 1 {
		return "Too many wrong passwords. Try again in 1 minute."
	}
	return fmt.Sprintf("Too many wrong passwords. Try again in %d minutes.", minutes)
}

// Session is a signed-in browser. Token goes in its cookie.
type Session struct {
	Token string
	Ends  time.Time
}

// SignIn checks passwords and keeps sessions.
type SignIn struct {
	records *records.Records
	clock   clock.Clock

	// guessing lets one password check run at a time, so that guesses sent
	// together cannot slip past the count of wrong ones.
	guessing sync.Mutex
}

// New returns the sign-in module.
func New(r *records.Records, c clock.Clock) *SignIn {
	return &SignIn{records: r, clock: c}
}

// NeedsSetup reports whether no password is set yet.
func (s *SignIn) NeedsSetup(ctx context.Context) (bool, error) {
	_, ok, err := s.records.PasswordHash(ctx)
	return !ok, err
}

// SetUp sets the first password and the name on printouts, and signs the
// browser in. It returns a *Problem for a mistake on the form, and
// ErrAlreadySetUp when a password is already set.
func (s *SignIn) SetUp(ctx context.Context, password, confirm, name string) (Session, error) {
	name = strings.TrimSpace(name)
	switch {
	case utf8.RuneCountInString(password) < MinPasswordLength:
		return Session{}, ErrShortPassword
	case password != confirm:
		return Session{}, ErrPasswordsDiffer
	case name == "":
		return Session{}, ErrNoName
	}
	hash, err := hashPassword(password)
	if err != nil {
		return Session{}, err
	}
	if err := s.records.SetUp(ctx, hash, name); errors.Is(err, records.ErrAlreadySetUp) {
		return Session{}, ErrAlreadySetUp
	} else if err != nil {
		return Session{}, err
	}
	// A wrong guess still being checked when the reset command ran can store
	// a wait after the reset cleared it. The new password starts with none.
	if err := s.records.SetWrongGuesses(ctx, 0, time.Time{}); err != nil {
		return Session{}, err
	}
	return s.startSession(ctx)
}

// SignIn starts a session when password is right, and returns
// ErrWrongPassword when it is not.
func (s *SignIn) SignIn(ctx context.Context, password string) (Session, error) {
	right, err := s.guess(ctx, password)
	if err != nil {
		return Session{}, err
	}
	if !right {
		return Session{}, ErrWrongPassword
	}
	return s.startSession(ctx)
}

// guess checks password against the stored hash and counts wrong guesses. It
// returns a *WaitError without checking while the mechanic has to wait.
func (s *SignIn) guess(ctx context.Context, password string) (bool, error) {
	s.guessing.Lock()
	defer s.guessing.Unlock()
	wrong, waitEnd, err := s.records.WrongGuesses(ctx)
	if err != nil {
		return false, err
	}
	now := s.clock.Now()
	if longest := now.Add(wait(wrong)); waitEnd.After(longest) {
		// The clock was set back. Wait no longer than the last wrong guess
		// earned, counted from now.
		waitEnd = longest
		if err := s.records.SetWrongGuesses(ctx, wrong, waitEnd); err != nil {
			return false, err
		}
	}
	if now.Before(waitEnd) {
		return false, &WaitError{Wait: waitEnd.Sub(now)}
	}
	hash, ok, err := s.records.PasswordHash(ctx)
	if err != nil || !ok {
		return false, err
	}
	right, err := checkPassword(hash, password)
	if err != nil {
		return false, err
	}
	if right {
		if wrong > 0 {
			err = s.records.SetWrongGuesses(ctx, 0, time.Time{})
		}
		return true, err
	}
	wrong++
	return false, s.records.SetWrongGuesses(ctx, wrong, now.Add(wait(wrong)))
}

// wait is how long the mechanic waits after the given number of wrong
// guesses in a row.
func wait(wrong int) time.Duration {
	if wrong < FreeGuesses {
		return 0
	}
	w := FirstWait
	for i := FreeGuesses; i < wrong && w < LongestWait; i++ {
		w *= 2
	}
	return min(w, LongestWait)
}

func (s *SignIn) startSession(ctx context.Context) (Session, error) {
	now := s.clock.Now()
	if err := s.records.RemoveSessionsEndedBy(ctx, now); err != nil {
		return Session{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, fmt.Errorf("signin: make a session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	ends := now.Add(SessionLength)
	if err := s.records.AddSession(ctx, tokenHash(token), ends); err != nil {
		return Session{}, err
	}
	return Session{Token: token, Ends: ends}, nil
}

// SignedIn reports whether token belongs to a session that has not ended.
func (s *SignIn) SignedIn(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	ends, ok, err := s.records.SessionEnd(ctx, tokenHash(token))
	if err != nil || !ok {
		return false, err
	}
	return s.clock.Now().Before(ends), nil
}

// SignOut ends the session that token belongs to.
func (s *SignIn) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.records.RemoveSession(ctx, tokenHash(token))
}

// The database keeps only a hash of each session token, so a copy of the
// database cannot be used to sign in.
func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Argon2id settings: the second option of RFC 9106 section 4, for machines
// with less memory, which suits a NAS.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	saltLen      = 16
)

// hashPassword returns a slow salted hash of password in the PHC string
// format: $argon2id$v=19$m=65536,t=3,p=4$<salt>$<key>.
func hashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("signin: make a salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// checkPassword reports whether password matches hash. It reads the settings
// from the hash, so hashes made with older settings still work.
func checkPassword(hash, password string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("signin: the stored password hash is not argon2id")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, fmt.Errorf("signin: the stored password hash has an unknown version %q", parts[2])
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false, fmt.Errorf("signin: read the stored password hash settings: %w", err)
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("signin: read the stored salt: %w", err)
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("signin: read the stored key: %w", err)
	}
	got := argon2.IDKey([]byte(password), salt, time, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// PrintoutName returns the name on printouts, the one typed on the setup
// screen. It is "" before setup.
func (s *SignIn) PrintoutName(ctx context.Context) (string, error) {
	return s.records.PrintoutName(ctx)
}

// SetPrintoutName changes the name on printouts. It returns ErrNoName for a
// blank name.
func (s *SignIn) SetPrintoutName(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrNoName
	}
	return s.records.SetPrintoutName(ctx, name)
}

// ChangePassword replaces the password and ends every session except the one
// token belongs to. It needs the current password, which counts as a guess,
// and returns a *Problem for a mistake on the form.
func (s *SignIn) ChangePassword(ctx context.Context, token, current, password, confirm string) error {
	right, err := s.guess(ctx, current)
	if err != nil {
		return err
	}
	switch {
	case !right:
		return ErrWrongCurrent
	case utf8.RuneCountInString(password) < MinPasswordLength:
		return ErrShortPassword
	case password != confirm:
		return ErrPasswordsDiffer
	}
	newHash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.records.ChangePassword(ctx, newHash, tokenHash(token))
}

// Reset removes the password and signs out every browser, so that the app
// shows the setup screen again. The name on printouts stays and fills in the
// setup screen.
func (s *SignIn) Reset(ctx context.Context) error {
	return s.records.ResetPassword(ctx)
}
