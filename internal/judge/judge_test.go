package judge_test

import (
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/judge"
	"github.com/umpty/fleetnote/internal/server"
)

func now() time.Time {
	return time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
}

func healthy() *server.Server {
	return &server.Server{
		Clock:  &server.Clock{Server: now(), Here: now()},
		System: &server.System{},
	}
}

func date(t *testing.T, text string) *server.Date {
	t.Helper()

	day, err := server.ParseDate(text)
	if err != nil {
		t.Fatalf("ParseDate: %v", err)
	}

	return &day
}

func expect(t *testing.T, one *server.Server, want ...string) {
	t.Helper()

	findings := judge.Findings(one)
	got := make([]string, 0, len(findings))

	for _, finding := range findings {
		got = append(got, string(finding.Level)+" "+string(finding.Topic)+": "+finding.Text)
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings = %q, want %q", got, want)
	}
}

func TestJudgesSupport(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		system server.System
		want   []string
	}{
		{name: "not known"},
		{name: "far away", system: server.System{SupportEnds: date(t, "2028-06-30")}},
		{
			name: "soon", system: server.System{SupportEnds: date(t, "2027-01-31")},
			want: []string{"notice support: support ends on 2027-01-31"},
		},
		{
			name: "last day", system: server.System{SupportEnds: date(t, "2026-12-27")},
			want: []string{"notice support: support ends on 2026-12-27"},
		},
		{
			name: "over", system: server.System{SupportEnds: date(t, "2026-12-26")},
			want: []string{"fault support: support ended on 2026-12-26"},
		},
		{name: "extended", system: server.System{SupportEnds: date(t, "2025-05-31"), ExtendedEnds: date(t, "2030-04-23")}},
		{
			name: "extended and over", system: server.System{SupportEnds: date(t, "2020-01-01"), ExtendedEnds: date(t, "2025-01-01")},
			want: []string{"fault support: support ended on 2025-01-01"},
		},
		{
			name: "sold", system: server.System{SupportEnds: date(t, "2024-06-30"), SupportSold: true, Support: "for those who pay"},
			want: []string{"notice support: support ended on 2024-06-30, except for those who pay"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			one := healthy()
			one.System = &test.system
			expect(t, one, test.want...)
		})
	}
}

func TestSaysNothingAboutSupportWithoutATime(t *testing.T) {
	t.Parallel()

	expect(t, &server.Server{System: &server.System{SupportEnds: date(t, "2020-01-01")}})
}

func TestJudgesDisksAndMemory(t *testing.T) {
	t.Parallel()

	one := healthy()
	one.Memory = &server.Memory{Total: 100 << 20, Available: 4 << 20}
	one.Disks = []server.Disk{
		{Mount: "/", Used: 84, Available: 16, Files: 100, FilesFree: 16},
		{Mount: "/a", Used: 85, Available: 15},
		{Mount: "/b", Used: 95, Available: 5},
		{Mount: "/c", Files: 1000, FilesFree: 50},
		{Mount: "/iso", Used: 100, ReadOnly: true},
	}

	expect(t, one,
		"notice disk: /a is 85% full",
		"fault disk: /b is 95% full",
		"fault disk: /c is 95% of its files used",
		"notice memory: 4.0 MiB of 100 MiB memory left")
}

func TestJudgesTheClock(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		drift time.Duration
		want  []string
	}{
		{5 * time.Minute, nil},
		{10 * time.Minute, []string{"notice clock: the clock is 10 minutes ahead"}},
		{-3 * time.Hour, []string{"notice clock: the clock is 3 hours behind"}},
	} {
		one := healthy()
		one.Clock.Server = now().Add(test.drift)
		expect(t, one, test.want...)
	}
}
