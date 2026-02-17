// Package assert provides test assertion helpers.
package assert

import "testing"

// FloatEquals compares two floats with a tolerance.
func FloatEquals(a, b, tolerance float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}

// FloatSliceEquals compares two float slices with a tolerance.
func FloatSliceEquals(a, b []float64, tolerance float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !FloatEquals(a[i], b[i], tolerance) {
			return false
		}
	}
	return true
}

// Float asserts that two floats are equal within tolerance.
func Float(t *testing.T, expected, actual, tolerance float64, msg string) {
	t.Helper()
	if !FloatEquals(expected, actual, tolerance) {
		t.Errorf("%s: expected %v, got %v (tolerance: %v)", msg, expected, actual, tolerance)
	}
}

// FloatSlice asserts that two float slices are equal within tolerance.
func FloatSlice(t *testing.T, expected, actual []float64, tolerance float64, msg string) {
	t.Helper()
	if !FloatSliceEquals(expected, actual, tolerance) {
		t.Errorf("%s: expected %v, got %v (tolerance: %v)", msg, expected, actual, tolerance)
	}
}
