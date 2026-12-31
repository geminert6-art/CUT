package streammedia

import "math/bits"

const pcmQ int64 = 1 << 24

// Half-away rounding is integer-only. These pinned Q48 factors represent
// 10^(+/- 2^k/20000), rounded to nearest. Integer milli-decibel gain is
// obtained by binary exponentiation; no platform libm or audio plug-in state
// affects the saved/editable source or the deterministic PCM receipt.
var gainUp = [...]uint64{
	281507384580438, 281539796181529, 281604630579356, 281734344169620,
	281993950624886, 282513881405431, 283556620625667, 285653659306634,
	289894377215455, 298565616465170, 316693968241663, 356319665402265,
	451065687742805, 722836029818871, 1856264212578323, 12241645304197212,
}
var gainDown = [...]uint64{
	281442572571753, 281410172163299, 281345382536023, 281215848027973,
	280956957901750, 280439892440419, 279408614545651, 277357421944374,
	273300100799749, 265362647756550, 250172628655204, 222351360890565,
	175646617925502, 109607378777338, 42681511595926, 6472019123696,
}

func gainCoefficient(milliDB int) int64 {
	factors := &gainUp
	if milliDB < 0 {
		factors, milliDB = &gainDown, -milliDB
	}
	v := uint64(1) << 48
	for k := 0; milliDB != 0; k, milliDB = k+1, milliDB>>1 {
		if milliDB&1 != 0 {
			hi, lo := bits.Mul64(v, factors[k])
			lo, carry := bits.Add64(lo, 1<<47, 0)
			v = ((hi + carry) << 16) | (lo >> 48)
		}
	}
	return int64((v + 1<<23) >> 24)
}
func roundRatio(n, d int64) int64 {
	if n < 0 {
		return -roundRatio(-n, d)
	}
	return (n + d/2) / d
}
func channelCoefficients(gain, pan int) (int64, int64) {
	g := gainCoefficient(gain)
	l, r := g, g
	if pan < 0 {
		r = roundRatio(g*int64(1000+pan), 1000)
	}
	if pan > 0 {
		l = roundRatio(g*int64(1000-pan), 1000)
	}
	return l, r
}

// For N >= 2 fade samples, the first endpoint of fade-in / final endpoint of
// fade-out is silent, and the other endpoint reaches unit gain. A one-sample
// fade is silence at just its boundary. Nonoverlap is checked at admission.
func faded(coefficient, position, length, in, out int64) int64 {
	if position < in {
		if in == 1 {
			return 0
		}
		return roundRatio(coefficient*position, in-1)
	}
	if remaining := length - position - 1; remaining < out {
		if out == 1 {
			return 0
		}
		return roundRatio(coefficient*remaining, out-1)
	}
	return coefficient
}
