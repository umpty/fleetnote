// Package words writes amounts the way the report shows them.
package words

import (
	"strconv"
	"time"
)

// Day is the unit in which most ages are told.
const Day = 24 * time.Hour

// Count returns "1 update" or "3 updates".
func Count(amount int, thing string) string {
	if amount == 1 {
		return "1 " + thing
	}

	return strconv.Itoa(amount) + " " + thing + "s"
}

// Length returns a duration in its largest fitting unit, such as "3 days". The sign is dropped.
func Length(length time.Duration) string {
	length = length.Abs()

	switch {
	case length >= 2*Day:
		return Count(int(length/Day), "day")
	case length >= 2*time.Hour:
		return Count(int(length/time.Hour), "hour")
	case length >= 2*time.Minute:
		return Count(int(length/time.Minute), "minute")
	default:
		return Count(int(length/time.Second), "second")
	}
}

// Size returns bytes in units of 1024, such as "3.8 GiB".
func Size(bytes uint64) string {
	const step = 1024

	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	value := float64(bytes)
	unit := 0

	const almost = step - 0.5

	for value >= almost && unit < len(units)-1 {
		value /= step
		unit++
	}

	const whole = 10

	digits := 0
	if unit > 0 && value < whole {
		digits = 1
	}

	return strconv.FormatFloat(value, 'f', digits, 64) + " " + units[unit]
}

// Percent returns the share of part in whole, rounded up like df does.
func Percent(part, whole uint64) int {
	const all = 100

	if whole == 0 {
		return 0
	}

	share := float64(part) / float64(whole) * all

	rounded := int(share)
	if float64(rounded) < share {
		rounded++
	}

	return min(rounded, all)
}
