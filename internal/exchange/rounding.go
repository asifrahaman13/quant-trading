package exchange

import (
	"math"
)

func roundToDecimals(v float64, decimals int) float64 {
	if decimals <= 0 {
		return math.Round(v)
	}
	pow := math.Pow10(decimals)
	return math.Round(v*pow) / pow
}

func roundToStep(v float64, step float64) float64 {
	if step <= 0 {
		return v
	}
	return math.Round(v/step) * step
}

func decimalsFromIncrement(inc float64) int {
	if inc <= 0 {
		return 0
	}
	// e.g. 0.001 -> 3 decimals, 0.1 -> 1
	s := math.Abs(inc)
	dec := 0
	for s < 1 && dec < 12 {
		s *= 10
		dec++
		// tolerate floating drift
		if math.Abs(s-math.Round(s)) < 1e-9 {
			break
		}
	}
	return dec
}

