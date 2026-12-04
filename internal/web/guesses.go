package web

import (
	"strconv"
	"time"

	"garage/internal/signin"
)

// retryAfter is the Retry-After header for a refused guess: the wait in whole
// seconds, rounded up.
func retryAfter(wait *signin.WaitError) string {
	return strconv.Itoa(int((wait.Wait + time.Second - 1) / time.Second))
}
