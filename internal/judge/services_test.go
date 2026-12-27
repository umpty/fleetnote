package judge_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

func before(length time.Duration) *time.Time {
	at := now().Add(-length)

	return &at
}

func TestJudgesUpdatesAndRestart(t *testing.T) {
	t.Parallel()

	one := healthy()
	one.Updates = &server.Updates{ListedAt: before(14 * words.Day), Waiting: []server.Update{{Name: "a"}}}
	one.Restart = &server.Restart{Reasons: []string{}}
	expect(t, one)

	one.Updates.Waiting = append(one.Updates.Waiting, server.Update{Name: "b", Security: true})
	expect(t, one, "notice updates: 1 update for security waits")

	one.Updates.Waiting = append(one.Updates.Waiting, server.Update{Name: "c", Security: true})
	one.Updates.ListedAt = before(40 * words.Day)
	one.Restart = &server.Restart{Needed: true, Reasons: []string{"this", "that", "more"}}
	expect(t, one,
		"notice updates: 2 updates for security wait",
		"notice updates: its list of packages is 40 days old, so newer updates are not known",
		"notice restart: a restart is needed: this; that and 1 other reason")

	one = healthy()
	one.Updates = &server.Updates{Missing: []string{"a"}}
	expect(t, one, "notice updates: 1 list of packages is missing, so more updates can be waiting")

	one.Updates.Missing = append(one.Updates.Missing, "b")
	expect(t, one, "notice updates: 2 lists of packages are missing, so more updates can be waiting")
}

func TestJudgesCertificates(t *testing.T) {
	t.Parallel()

	certificate := func(name string, lived, left time.Duration, used bool) *server.Certificate {
		return &server.Certificate{
			Names: []string{name}, Starts: now().Add(-lived), Ends: now().Add(left), InUse: used, Seen: []string{"port 443", "/a"},
		}
	}

	one := healthy()
	one.Certificates = []*server.Certificate{
		certificate("long", 60*words.Day, 30*words.Day, true),
		certificate("soon", 75*words.Day, 15*words.Day, true),
		certificate("yearly", 340*words.Day, 20*words.Day, true),
		certificate("short", 3*words.Day, 3*words.Day, true),
		certificate("short and late", 5*words.Day, words.Day, true),
		certificate("over", 90*words.Day, -3*words.Day, true),
		certificate("lying around", 90*words.Day, -3*words.Day, false),
		certificate("future", -2*words.Day, 90*words.Day, true),
	}
	one.Certificates[5].Names = nil
	one.Certificates = append(one.Certificates, certificate("named", 90*words.Day, -3*words.Day, true))
	one.Certificates[8].Seen = []string{"/a", "/b", "/c", "/d"}

	expect(t, one,
		"fault certificates: a certificate without a name ended 3 days ago (port 443, /a)",
		"fault certificates: future only starts in 2 days (port 443, /a)",
		"notice certificates: soon ends in 15 days (port 443, /a)",
		"notice certificates: yearly ends in 20 days (port 443, /a)",
		"notice certificates: short and late ends in 24 hours (port 443, /a)",
		"notice certificates: lying around ended 3 days ago, and nothing was seen to use it (port 443, /a)",
		"notice certificates: named ended 3 days ago, and a setting names it (/a, /b, /c and 1 other place)")

	one.Clock = nil
	expect(t, one)
}

func TestDoesNotTrustTheClockOfTheServer(t *testing.T) {
	t.Parallel()

	one := healthy()
	one.Clock.Server = now().Add(-30 * words.Day)
	one.Certificates = []*server.Certificate{{Names: []string{"a"}, Ends: now().Add(-words.Day), InUse: true, Seen: []string{"port 443"}}}

	expect(t, one, "fault certificates: a ended 24 hours ago (port 443)", "notice clock: the clock is 30 days behind")
}

func TestJudgesJobs(t *testing.T) {
	t.Parallel()

	one := healthy()
	one.FailedUnits = []server.Unit{{Name: "nginx.service", Since: before(3 * words.Day)}, {Name: "backup.service"}}
	one.Jobs = []server.Job{
		{Name: "backup.timer", Result: "failed"},
		{Name: "report.timer", Result: "failed"},
		{Name: "fine.timer", Result: "ok"},
	}

	expect(t, one,
		"fault jobs: nginx.service failed 3 days ago",
		"fault jobs: backup.service failed",
		"fault jobs: the last run of report.timer failed")
}

func TestCountsManyFailedServices(t *testing.T) {
	t.Parallel()

	one := healthy()
	want := make([]string, 0, 11)

	for i := range 12 {
		name := "unit" + strconv.Itoa(i)
		one.FailedUnits = append(one.FailedUnits, server.Unit{Name: name})

		if i < 10 {
			want = append(want, "fault jobs: "+name+" failed")
		}
	}

	expect(t, one, append(want, "fault jobs: and 2 failed services more")...)
}

const running = "running"

func TestJudgesContainersUsersAndBackups(t *testing.T) {
	t.Parallel()

	one := healthy()
	one.Containers = []server.Container{
		{Name: "loop", State: "restarting"},
		{Name: "ill", Owner: "web", State: running, Health: "unhealthy"},
		{Name: "was ill", State: "exited", Health: "unhealthy", Built: before(900 * words.Day)},
		{Name: "old", State: running, Image: "nginx:1.19", Built: before(400 * words.Day)},
		{Name: "new", State: running, Built: before(300 * words.Day)},
	}
	one.Users = []server.User{{Name: "a", Password: "none"}, {Name: "b", Password: "set"}, {Name: "c", Password: "none", SSHPassword: new(true)}}
	one.Backups = []server.Backup{
		{Name: "/a", Failed: true, Note: "there is nothing at this path"},
		{Name: "/b", Last: before(9 * words.Day)},
		{Name: "/c", Last: before(words.Day)},
		{Name: "/d", Note: "it has not run since the start"},
	}

	expect(t, one,
		"fault containers: loop is restarting",
		"fault containers: ill of web is unhealthy",
		"fault users: c gets in over SSH with an empty password",
		"fault backup: /a: there is nothing at this path",
		"notice containers: old runs an image of 400 days old (nginx:1.19)",
		"notice users: a has an empty password",
		"notice backup: /b: the last one is 9 days old")
}
