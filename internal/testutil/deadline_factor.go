package testutil

import (
	"fmt"
	"math"
	"math/big"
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
	scaled, ok := scaleExactly(base, factor)
	if !ok {
		return 0, fmt.Errorf("%s=%q: scaling %v overflows a time.Duration", DeadlineFactorEnv, raw, base)
	}
	return scaled, nil
}

// scaleExactly returns base*factor rounded half away from zero to whole
// nanoseconds. The product is exact until that rounding, so a factor of 1 is
// the identity for every base. ok is false only when the rounded result does
// not fit a time.Duration.
func scaleExactly(base time.Duration, factor float64) (scaled time.Duration, ok bool) {
	product := new(big.Rat).SetFloat64(factor)
	product.Mul(product, new(big.Rat).SetInt64(int64(base)))
	negative := product.Sign() < 0
	numerator := new(big.Int).Abs(product.Num())
	rounded, remainder := new(big.Int).QuoRem(numerator, product.Denom(), new(big.Int))
	if remainder.Lsh(remainder, 1).Cmp(product.Denom()) >= 0 {
		rounded.Add(rounded, big.NewInt(1))
	}
	if negative {
		rounded.Neg(rounded)
	}
	if !rounded.IsInt64() {
		return 0, false
	}
	return time.Duration(rounded.Int64()), true
}
