package probe

import (
	"strconv"
	"strings"
	"time"
)

// stamp reads a time the way systemd writes it with the zone set to UTC. Nil means that there is none.
func stamp(text string) *time.Time {
	at, err := time.Parse("Mon 2006-01-02 15:04:05 MST", strings.TrimSpace(text))
	if err != nil {
		return nil
	}

	at = at.UTC()

	return &at
}

// iso reads the time of a container engine. The years before 2000 are what a build writes that wants no date.
func iso(text string) *time.Time {
	const firstYear = 2000

	text = strings.TrimSpace(text)

	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST"} {
		if at, err := time.Parse(layout, text); err == nil && at.Year() >= firstYear {
			at = at.UTC().Truncate(time.Second)

			return &at
		}
	}

	return nil
}

// span reads a length of time such as 1d 7h 41min 24.554504s.
func span(text string) (time.Duration, bool) {
	const (
		day          = 24 * time.Hour
		week         = 7 * day
		year         = 31557600 * time.Second
		monthsOfYear = 12
	)

	units := map[string]time.Duration{
		"us": time.Microsecond, "ms": time.Millisecond, "s": time.Second, "min": time.Minute, "h": time.Hour,
		"d": day, "w": week, "month": year / monthsOfYear, "y": year,
	}

	words := strings.Fields(text)

	var total time.Duration

	for _, word := range words {
		digits := strings.IndexFunc(word, func(symbol rune) bool { return symbol != '.' && (symbol < '0' || symbol > '9') })
		if digits < 1 {
			return 0, false
		}

		value, err := strconv.ParseFloat(word[:digits], 64)
		unit, known := units[word[digits:]]

		if err != nil || !known {
			return 0, false
		}

		total += time.Duration(value * float64(unit))
	}

	return total, len(words) > 0
}

// newest returns the latest of the times in seconds that stand at the start of the lines.
func newest(rows []string) *time.Time {
	var last uint64

	for _, row := range rows {
		word, _, _ := strings.Cut(row, " ")
		if seconds, valid := number64(word); valid {
			last = max(last, seconds)
		}
	}

	if last == 0 {
		return nil
	}

	at := moment(last)

	return &at
}
