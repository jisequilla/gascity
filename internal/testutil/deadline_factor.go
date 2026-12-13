package testutil

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"testing"
	"time"
)

// DeadlineFactorEnv names the environment variable that multiplies the
// deadlines of slow-I/O tests. Unset means a factor of 1, so CI is unchanged.
const DeadlineFactorEnv = "GC_TEST_DEADLINE_FACTOR"

// ScaleDeadline returns base multiplied by the factor in GC_TEST_DEADLINE_FACTOR.
// With the variable unset it returns base. A value that is not a finite number
// greater than 0, or that overflows time.Duration, fails the test. The variable
// is read at each call, so t.Setenv takes effect.
func ScaleDeadline(t testing.TB, base time.Duration) time.Duration {
	scaled, err := scaleDeadlineFromEnv(os.LookupEnv, base)
	if err != nil {
		t.Helper()
		t.Fatalf("%v", err)
	}
	return scaled
}

func scaleDeadlineFromEnv(lookup func(string) (string, bool), base time.Duration) (time.Duration, error) {
	raw, ok := lookup(DeadlineFactorEnv)
	if !ok {
		return base, nil
	}
	factor, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(factor) || math.IsInf(factor, 0) || factor <= 0 {
		return 0, fmt.Errorf("%s=%q: want a finite number greater than 0", DeadlineFactorEnv, raw)
	}
	scaled := float64(base) * factor
	if scaled >= math.MaxInt64 || scaled <= math.MinInt64 {
		return 0, fmt.Errorf("%s=%q: scaling %v overflows a time.Duration", DeadlineFactorEnv, raw, base)
	}
	return time.Duration(math.Round(scaled)), nil
}
