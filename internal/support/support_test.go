package support_test

import (
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/support"
)

const ubuntu = "ubuntu"

const alpine = "alpine"

func TestKnowsTheEndOfSupport(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name            string
		release         support.Release
		ends, extended  string
		note            string
		isRolling, sold bool
	}{
		{name: "Debian", release: support.Release{ID: "debian", Version: "12"}, ends: "2028-06-30", note: "by the LTS team from 2026-07-11"},
		{name: "Raspbian", release: support.Release{ID: "raspbian", Version: "11"}, ends: "2026-08-31", note: "by the LTS team from 2024-08-14"},
		{name: "Ubuntu", release: support.Release{ID: ubuntu, Version: "20.04"}, ends: "2025-05-31", note: "with Ubuntu Pro until 2030-04-23"},
		{
			name: "Ubuntu Pro", release: support.Release{ID: ubuntu, Version: "20.04", IsExtended: true},
			ends: "2025-05-31", extended: "2030-04-23", note: "with Ubuntu Pro until 2030-04-23",
		},
		{name: "Ubuntu without Pro", release: support.Release{ID: ubuntu, Version: "25.10", IsExtended: true}, ends: "2026-07-09"},
		{name: "major version", release: support.Release{ID: "almalinux", Version: "9.6"}, ends: "2032-05-31"},
		{name: "branch", release: support.Release{ID: alpine, Version: "3.20.3"}, ends: "2026-04-01"},
		{name: "not a branch", release: support.Release{ID: alpine, Version: "3.2"}, ends: "2017-05-01"},
		{name: "CentOS", release: support.Release{ID: "centos", Version: "8", Name: "CentOS Linux"}, ends: "2021-12-31"},
		{name: "CentOS Stream", release: support.Release{ID: "centos", Version: "9", Name: "CentOS Stream"}, ends: "2027-05-31"},
		{
			name: "Red Hat", release: support.Release{ID: "rhel", Version: "7.9"},
			ends: "2024-06-30", note: "for those who buy extended support until 2029-05-31", sold: true,
		},
		{name: "Arch", release: support.Release{ID: "arch"}, isRolling: true},
		{name: "Alpine edge", release: support.Release{ID: alpine, Version: "3.26.0_alpha20261127"}, isRolling: true},
		{name: "says it itself", release: support.Release{ID: "other", Version: "1", Ends: "2030-01-02"}, ends: "2030-01-02"},
		{name: "not known", release: support.Release{ID: "other", Version: "1", Ends: "soon"}},
		{name: "version not known", release: support.Release{ID: "debian", Version: "99"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := support.Find(test.release)
			if day(got.Ends) != test.ends || day(got.ExtendedEnds) != test.extended {
				t.Errorf("ends %s and %s, want %q and %q", day(got.Ends), day(got.ExtendedEnds), test.ends, test.extended)
			}

			if got.Rolling != test.isRolling || got.Sold != test.sold || got.Note != test.note {
				t.Errorf("Find = %+v, want rolling %v, sold %v, note %q", got, test.isRolling, test.sold, test.note)
			}
		})
	}
}

func day(date *server.Date) string {
	if date == nil {
		return ""
	}

	return date.String()
}

func TestTheTableHasADate(t *testing.T) {
	t.Parallel()

	if _, err := time.Parse(time.DateOnly, support.Date()); err != nil {
		t.Errorf("Date: %v", err)
	}
}
