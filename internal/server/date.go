package server

import (
	"fmt"
	"time"
)

// Date is a day without a time, in the zone of nobody.
type Date struct {
	day time.Time
}

// ParseDate reads a day such as 2028-06-30.
func ParseDate(text string) (Date, error) {
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return Date{}, fmt.Errorf("date %q: %w", text, err)
	}

	return Date{day}, nil
}

// String returns the day as 2028-06-30.
func (d Date) String() string {
	return d.day.Format(time.DateOnly)
}

// Until returns the time between now and the start of the day, negative when it is past.
func (d Date) Until(now time.Time) time.Duration {
	return d.day.Sub(now)
}

// MarshalText writes the day as 2028-06-30.
func (d Date) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText reads what MarshalText wrote.
func (d *Date) UnmarshalText(text []byte) error {
	date, err := ParseDate(string(text))
	*d = date

	return err
}
