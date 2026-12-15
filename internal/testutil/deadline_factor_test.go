package testutil

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func lookupOf(value string, set bool) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if name != DeadlineFactorEnv {
			return "", false
		}
		return value, set
	}
}

func TestScaleDeadlineFromEnvScales(t *testing.T) {
	tests := []struct {
		name  string
		value string
		set   bool
		base  time.Duration
		want  time.Duration
	}{
		{"unset is identity", "", false, 10 * time.Second, 10 * time.Second},
		{"one is identity", "1", true, 10 * time.Second, 10 * time.Second},
		{"integer factor", "4", true, 10 * time.Second, 40 * time.Second},
		{"fractional factor", "2.5", true, 10 * time.Second, 25 * time.Second},
		{"shrinking factor", "0.5", true, 10 * time.Second, 5 * time.Second},
		{"zero base stays zero", "4", true, 0, 0},
		{"one is identity at the largest base", "1", true, math.MaxInt64, math.MaxInt64},
		{"one is identity at the smallest base", "1", true, math.MinInt64, math.MinInt64},
		{"one is identity above 2^53", "1", true, 9007199254740993, 9007199254740993},
		{"half of an odd base above 2^53 rounds away from zero", "0.5", true, 9007199254740993, 4503599627370497},
		{"half of a negative odd base rounds away from zero", "0.5", true, -9007199254740993, -4503599627370497},
		{"half of the largest base", "0.5", true, math.MaxInt64, 4611686018427387904},
		{"half a nanosecond rounds up", "0.25", true, 2, 1},
		{"below half a nanosecond rounds down", "0.2", true, 2, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := scaleDeadlineFromEnv(lookupOf(tc.value, tc.set), tc.base)
			if err != nil {
				t.Fatalf("scaleDeadlineFromEnv: %v", err)
			}
			if got != tc.want {
				t.Fatalf("scaleDeadlineFromEnv(%q, %v) = %v, want %v", tc.value, tc.base, got, tc.want)
			}
		})
	}
}

func TestScaleDeadlineFromEnvRejects(t *testing.T) {
	for _, value := range []string{"abc", "", "0", "-2", "NaN", "Inf", "-Inf", " 2"} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			got, err := scaleDeadlineFromEnv(lookupOf(value, true), 10*time.Second)
			if err == nil {
				t.Fatalf("scaleDeadlineFromEnv(%q) = %v, want an error", value, got)
			}
			if !strings.Contains(err.Error(), DeadlineFactorEnv) || !strings.Contains(err.Error(), fmt.Sprintf("%q", value)) {
				t.Fatalf("error %q does not name %s and the quoted value %q", err, DeadlineFactorEnv, value)
			}
		})
	}
}

func TestScaleDeadlineFromEnvRejectsOverflow(t *testing.T) {
	got, err := scaleDeadlineFromEnv(lookupOf("1e30", true), 10*time.Second)
	if err == nil {
		t.Fatalf("scaleDeadlineFromEnv(1e30) = %v, want an overflow error", got)
	}
	if !strings.Contains(err.Error(), DeadlineFactorEnv) || !strings.Contains(err.Error(), "1e30") {
		t.Fatalf("overflow error %q does not name %s and the value", err, DeadlineFactorEnv)
	}
	if got < 0 {
		t.Fatalf("overflow returned a negative duration %v", got)
	}
}

func TestScaleDeadlineFromEnvRejectsOverflowAtTheBounds(t *testing.T) {
	tests := []struct {
		name  string
		value string
		base  time.Duration
	}{
		{"largest base doubled", "2", math.MaxInt64},
		{"smallest base doubled", "2", math.MinInt64},
		{"largest base times just above one", "1.0000000000000002", math.MaxInt64},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := scaleDeadlineFromEnv(lookupOf(tc.value, true), tc.base)
			if err == nil {
				t.Fatalf("scaleDeadlineFromEnv(%q, %v) = %v, want an overflow error", tc.value, tc.base, got)
			}
			if !strings.Contains(err.Error(), DeadlineFactorEnv) || !strings.Contains(err.Error(), tc.value) {
				t.Fatalf("overflow error %q does not name %s and %q", err, DeadlineFactorEnv, tc.value)
			}
		})
	}
}

type recordingTB struct {
	testing.TB
	failures []string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
	panic(r)
}

func callScaleDeadline(rec *recordingTB, base time.Duration) (got time.Duration) {
	defer func() {
		if recovered := recover(); recovered != nil && recovered != rec {
			panic(recovered)
		}
	}()
	return ScaleDeadline(rec, base)
}

func TestScaleDeadlineReadsTheEnvironmentEachCall(t *testing.T) {
	t.Setenv(DeadlineFactorEnv, "4")
	rec := &recordingTB{TB: t}
	if got := callScaleDeadline(rec, 10*time.Second); got != 40*time.Second || len(rec.failures) != 0 {
		t.Fatalf("factor 4: got %v, failures %v, want 40s and none", got, rec.failures)
	}
	t.Setenv(DeadlineFactorEnv, "2")
	if got := callScaleDeadline(rec, 10*time.Second); got != 20*time.Second {
		t.Fatalf("factor 2 after 4: got %v, want 20s (the variable is read at each call)", got)
	}
}

func TestScaleDeadlineFailsTheTestOnABadFactor(t *testing.T) {
	t.Setenv(DeadlineFactorEnv, "abc")
	rec := &recordingTB{TB: t}
	callScaleDeadline(rec, 10*time.Second)
	if len(rec.failures) != 1 || !strings.Contains(rec.failures[0], DeadlineFactorEnv) {
		t.Fatalf("failures = %v, want one failure naming %s", rec.failures, DeadlineFactorEnv)
	}
}
