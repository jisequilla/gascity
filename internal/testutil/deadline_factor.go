package testutil

import (
	"testing"
	"time"
)

// DeadlineFactorEnv names the environment variable that multiplies the
// deadlines of slow-I/O tests. Unset means a factor of 1.
const DeadlineFactorEnv = "GC_TEST_DEADLINE_FACTOR"

// ScaleDeadline returns base multiplied by the factor in GC_TEST_DEADLINE_FACTOR.
func ScaleDeadline(t testing.TB, base time.Duration) time.Duration {
	return base
}

func scaleDeadlineFromEnv(lookup func(string) (string, bool), base time.Duration) (time.Duration, error) {
	return base, nil
}
