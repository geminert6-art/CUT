// Package timeline defines CUT's dependency-free portable editing algebra.
// Times are exact rational presentation seconds; no device paths enter documents.
package timeline

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

const maxInt = int64(9007199254740991)
const maxDenominator = int64(1000000000)
const MaxDurationSeconds = 7200

type Time struct {
	Numerator   int64 `json:"numerator"`
	Denominator int64 `json:"denominator"`
}

func (t Time) Rat() *big.Rat { return new(big.Rat).SetFrac64(t.Numerator, t.Denominator) }
func (t Time) Valid() bool {
	if t.Denominator < 1 || t.Denominator > maxDenominator || t.Numerator > maxInt || t.Numerator < -maxInt {
		return false
	}
	return t.Rat().Denom().Int64() == t.Denominator
}
func ratTime(r *big.Rat) (Time, error) {
	if !r.Num().IsInt64() || !r.Denom().IsInt64() {
		return Time{}, fmt.Errorf("time outside portable rational bounds")
	}
	t := Time{r.Num().Int64(), r.Denom().Int64()}
	if !t.Valid() {
		return Time{}, fmt.Errorf("time outside portable rational bounds")
	}
	return t, nil
}
func NewTime(n, d int64) (Time, error) {
	if d <= 0 {
		return Time{}, fmt.Errorf("denominator must be positive")
	}
	return ratTime(new(big.Rat).SetFrac64(n, d))
}
func (t Time) String() string { return fmt.Sprintf("%d/%d", t.Numerator, t.Denominator) }
func (t Time) Cmp(u Time) int { return t.Rat().Cmp(u.Rat()) }
func (t Time) Add(u Time) (Time, error) {
	if !t.Valid() || !u.Valid() {
		return Time{}, fmt.Errorf("invalid time")
	}
	return ratTime(new(big.Rat).Add(t.Rat(), u.Rat()))
}
func Minus(t, u Time) (Time, error) {
	if !t.Valid() || !u.Valid() {
		return Time{}, fmt.Errorf("invalid time")
	}
	return ratTime(new(big.Rat).Sub(t.Rat(), u.Rat()))
}
func ParseTime(s string) (Time, error) {
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		return Time{}, fmt.Errorf("use numerator/denominator seconds")
	}
	n, e := strconv.ParseInt(a, 10, 64)
	if e != nil {
		return Time{}, e
	}
	d, e := strconv.ParseInt(b, 10, 64)
	if e != nil {
		return Time{}, e
	}
	return NewTime(n, d)
}
func Frames(n int64, fps Time) (Time, error) {
	if !fps.Valid() || fps.Numerator <= 0 {
		return Time{}, fmt.Errorf("invalid frame rate")
	}
	return ratTime(new(big.Rat).Quo(new(big.Rat).SetInt64(n), fps.Rat()))
}

// round nonnegative rational ticks to nearest integer, ties towards later.
func rounded(r *big.Rat) (int64, error) {
	if r.Sign() < 0 {
		return 0, fmt.Errorf("negative tick")
	}
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if rem.Lsh(rem, 1).Cmp(r.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, fmt.Errorf("tick overflow")
	}
	return q.Int64(), nil
}
func ceil(r *big.Rat) int64 {
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.Int64()
}
func exactTicks(t, rate Time) bool { return new(big.Rat).Mul(t.Rat(), rate.Rat()).IsInt() }
func nonneg(t Time) bool           { return t.Valid() && t.Numerator >= 0 }
func duration(t Time) bool {
	return nonneg(t) && t.Numerator > 0 && t.Cmp(Time{MaxDurationSeconds, 1}) <= 0
}
