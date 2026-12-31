package timeline2

import "math/big"

// affineFrameClock is exactly (base+offset*step)/den for this *entire clip*.
// If a project clock cannot safely use signed int64 at every valid offset,
// existing arbitrary-precision mapping remains the fallback. This makes the
// common mixed-FPS paths allocation-free in SourceAt without float drift.
type affineFrameClock struct{ base, step, den int64 }

func makeAffineClock(base, step *big.Rat, frames int64) affineFrameClock {
	if frames < 1 || base.Sign() < 0 || step.Sign() <= 0 {
		return affineFrameClock{}
	}
	g := new(big.Int).GCD(nil, nil, base.Denom(), step.Denom())
	den := new(big.Int).Quo(base.Denom(), g)
	den.Mul(den, step.Denom())
	if !den.IsInt64() {
		return affineFrameClock{}
	}
	b := new(big.Int).Quo(den, base.Denom())
	b.Mul(b, base.Num())
	s := new(big.Int).Quo(den, step.Denom())
	s.Mul(s, step.Num())
	if !b.IsInt64() || !s.IsInt64() {
		return affineFrameClock{}
	}
	last := new(big.Int).Mul(s, big.NewInt(frames-1))
	if !last.Add(last, b).IsInt64() {
		return affineFrameClock{}
	}
	return affineFrameClock{b.Int64(), s.Int64(), den.Int64()}
}
