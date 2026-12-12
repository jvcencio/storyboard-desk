package mediafile

import "math"

// VisibleGap reports a difference of at least one millisecond. Shot boundaries
// are saved on a millisecond clock, while frame durations often include
// fractional milliseconds. The epsilon keeps an exact 1 ms gap visible after
// subtracting two floating-point timestamps. Never use this to extend a trim.
func VisibleGap(seconds float64) bool { return seconds >= .001-1e-10 }

// Fit keeps the in point unless there is too little footage after it.
// Move it earlier only by the shortage, never beyond the source bounds.
func Fit(start, duration, target float64) (float64, float64, bool) {
	if !(start >= 0 && start < duration && duration <= 7200 && target > 0 && target <= duration) {
		return 0, 0, false
	}
	// Avoid long fractional tails in editable number fields.
	seconds := func(n float64) float64 { return math.Round(n*1e9) / 1e9 }
	if start+target >= duration {
		return seconds(duration - target), duration, true
	}
	return start, min(duration, seconds(start+target)), true
}
