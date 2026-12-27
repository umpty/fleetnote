package words_test

import (
	"math"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/words"
)

func TestTellsLengths(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		length time.Duration
		want   string
	}{
		{0, "0 seconds"},
		{time.Second, "1 second"},
		{119 * time.Second, "119 seconds"},
		{2 * time.Minute, "2 minutes"},
		{119 * time.Minute, "119 minutes"},
		{2 * time.Hour, "2 hours"},
		{47 * time.Hour, "47 hours"},
		{2 * words.Day, "2 days"},
		{-3 * words.Day, "3 days"},
		{400*words.Day + 1, "400 days"},
		{math.MaxInt64, "106751 days"},
	} {
		if got := words.Length(test.length); got != test.want {
			t.Errorf("Length(%v) = %q, want %q", test.length, got, test.want)
		}
	}
}

func TestTellsSizes(t *testing.T) {
	t.Parallel()

	for size, want := range map[uint64]string{
		0:           "0 B",
		1023:        "1023 B",
		1<<30 - 1:   "1.0 GiB",
		1024:        "1.0 KiB",
		10 << 20:    "10 MiB",
		3900 << 20:  "3.8 GiB",
		1<<64 - 1:   "16 EiB",
		205 << 30:   "205 GiB",
		1536 * 1024: "1.5 MiB",
	} {
		if got := words.Size(size); got != want {
			t.Errorf("Size(%d) = %q, want %q", size, got, want)
		}
	}
}

func TestRoundsAShareUp(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		part, whole uint64
		want        int
	}{{0, 0, 0}, {0, 10, 0}, {1, 1000, 1}, {50, 100, 50}, {501, 1000, 51}, {100, 100, 100}, {5, 1, 100}} {
		if got := words.Percent(test.part, test.whole); got != test.want {
			t.Errorf("Percent(%d, %d) = %d, want %d", test.part, test.whole, got, test.want)
		}
	}
}
