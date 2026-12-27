package report_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const (
	root     = "root"
	noneSeen = "none seen"
	noAnswer = "no answer"
)

func now() time.Time {
	return time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
}

func before(length time.Duration) *time.Time {
	at := now().Add(-length)

	return &at
}

func day(t *testing.T, text string) *server.Date {
	t.Helper()

	date, err := server.ParseDate(text)
	if err != nil {
		t.Fatalf("ParseDate: %v", err)
	}

	return &date
}

func full(t *testing.T) *server.Server {
	t.Helper()

	return &server.Server{
		Name: "web1", Reached: true, Complete: true,
		Login:  &server.Login{User: "ops"},
		Clock:  &server.Clock{Server: now(), Here: now(), BootedAt: before(43 * words.Day)},
		System: &server.System{Name: "Debian 12", Architecture: "x86_64", SupportEnds: day(t, "2028-06-30"), Support: "by the LTS team from 2026-07-11"},
		Updates: &server.Updates{Manager: "apt", SecurityKnown: true, ListedAt: before(3 * time.Hour), Waiting: []server.Update{
			{Name: "a", Security: true}, {Name: "b"},
		}},
		Restart: &server.Restart{Needed: true},
		Certificates: []*server.Certificate{
			{Names: []string{"old.example"}, Ends: *before(words.Day)},
			{Names: []string{"shop.example"}, Ends: now().Add(30 * words.Day)},
		},
		FailedUnits: []server.Unit{{Name: "x"}},
		Jobs:        []server.Job{{Name: "a"}, {Name: "b"}},
		Disks:       []server.Disk{{Mount: "/", Size: 40 << 30, Used: 10 << 30, Available: 30 << 30}},
		Memory:      &server.Memory{Total: 8 << 30, Available: 2 << 30, SwapTotal: 1 << 30, SwapAvailable: 1 << 30},
		Containers: []server.Container{
			{Name: "a", State: "running", Image: "nginx", Built: before(10 * words.Day)},
			{Name: "b", State: "exited", Image: "job", Built: before(20 * words.Day)},
		},
		Ports: []server.Port{{Port: 22, Protocol: "tcp", Program: "sshd", Open: true}, {Port: 53, Protocol: "udp"}},
		Users: []server.User{
			{Name: root, Admin: []string{root}},
			{Name: "ops", Admin: []string{"group sudo"}, Password: "set", SSHPassword: new(true), SSHKey: new(false), Keys: []server.Key{{}, {}}},
			{Name: "old", Password: "none", SSHPassword: new(false), Expired: true, Keys: []server.Key{}},
		},
		SSH:     &server.SSH{Limits: []string{"allowusers ops"}},
		Backups: []server.Backup{{Name: "restic.timer", Last: before(5 * time.Hour)}, {Name: "/srv", Note: "there is nothing at this path"}},
		Unread:  []server.Unread{{What: "a", Why: "it needs root"}, {What: "b", Why: noAnswer}, {What: "c", Why: "it needs root"}},
		Findings: []server.Finding{
			{Level: server.Fault, Topic: server.TopicJobs, Text: "x failed"}, {Level: server.Notice, Topic: server.TopicRestart, Text: "a restart is needed"},
		},
	}
}

func TestWritesAServer(t *testing.T) {
	t.Parallel()

	made := report.Report{Servers: []*server.Server{full(t)}}

	const want = `web1  Debian 12, x86_64, up 43 days, as ops, without root
  fault         x failed
  notice        a restart is needed
  support       until 2028-06-30, by the LTS team from 2026-07-11
  updates       2 waiting, 1 for security, list of 3 hours ago
  restart       needed
  certificates  old.example ended 2026-12-26, shop.example until 2027-01-26
  jobs          2 scheduled jobs, 1 failed service
  disk          / 25% of 40 GiB
  memory        2.0 GiB of 8.0 GiB left, swap 1.0 GiB of 1.0 GiB left
  containers    1 running, 1 not, oldest image job of 20 days ago
  ports         22/tcp sshd; only local 53/udp
  users         root (keys not known), ops (group sudo, 2 keys that SSH does not take, password also over SSH), old (no key, empty password not over SSH, expired); over SSH with allowusers ops
  backup        restic.timer 5 hours ago, /srv there is nothing at this path
  not read      a, c: it needs root
                b: no answer

1 server, 1 with a fault
`
	if got := made.Text(false); got != want {
		t.Errorf("Text = %s\nwant %s", got, want)
	}
}

func TestSaysWhatIsNotKnown(t *testing.T) {
	t.Parallel()

	one := &server.Server{Name: "web1", Reached: true, Login: &server.Login{User: root, Root: true}, System: &server.System{Name: "Linux", Architecture: "x86_64", Container: "lxc"}}
	facts := report.Facts(one)

	for _, fact := range facts {
		if fact.Text != "not known" {
			t.Errorf("%s = %q, want not known", fact.Topic, fact.Text)
		}
	}

	if got, want := report.Headline(one), "Linux, x86_64, lxc container, as root"; got != want {
		t.Errorf("Headline = %q, want %q", got, want)
	}
}

func TestWritesOtherFacts(t *testing.T) {
	t.Parallel()

	one := full(t)
	one.System = &server.System{Rolling: true}
	one.Updates = &server.Updates{Manager: "apk", Waiting: []server.Update{{}}}
	one.Restart = &server.Restart{}
	one.Certificates = []*server.Certificate{}
	one.FailedUnits = nil
	one.Containers = []server.Container{}
	one.Backups = []server.Backup{}
	one.Ports = nil

	for i := range 14 {
		one.Ports = append(one.Ports, server.Port{Port: i, Protocol: "tcp", Open: true})
	}

	for _, want := range []report.Fact{
		{Topic: server.TopicSupport, Text: "rolling, for as long as it is updated"},
		{Topic: server.TopicUpdates, Text: "1 waiting, apk does not tell which are for security"},
		{Topic: server.TopicRestart, Text: "not needed"},
		{Topic: server.TopicCertificates, Text: noneSeen},
		{Topic: server.TopicJobs, Text: "2 scheduled jobs, failed services not known"},
		{Topic: server.TopicContainers, Text: "none"},
		{Topic: server.TopicBackup, Text: noneSeen},
		{Topic: server.TopicPorts, Text: "0/tcp, 1/tcp, 2/tcp, 3/tcp, 4/tcp, 5/tcp, 6/tcp, 7/tcp, 8/tcp, 9/tcp, 10/tcp, 11/tcp and 2 more"},
	} {
		if !slices.Contains(report.Facts(one), want) {
			t.Errorf("facts = %+v, want %+v in it", report.Facts(one), want)
		}
	}

	one.FailedUnits = []server.Unit{}
	one.System = &server.System{SupportEnds: day(t, "2025-05-31"), ExtendedEnds: day(t, "2030-04-23")}

	if facts := report.Facts(one); facts[0].Text != "until 2025-05-31, with Ubuntu Pro until 2030-04-23" || facts[4].Text != "2 scheduled jobs, no failed service" {
		t.Errorf("facts = %+v", facts)
	}
}

func TestDoesNotSayNoneWithoutALook(t *testing.T) {
	t.Parallel()

	one := full(t)
	one.Updates = &server.Updates{Missing: []string{"a", "b"}}
	one.Containers = []server.Container{}
	one.Jobs = []server.Job{}
	one.Unread = []server.Unread{{Topic: server.TopicContainers}, {Topic: server.TopicJobs}}

	for _, want := range []report.Fact{
		{Topic: server.TopicUpdates, Text: "at least 0 waiting, 2 lists missing"},
		{Topic: server.TopicContainers, Text: noneSeen},
		{Topic: server.TopicJobs, Text: "0 scheduled jobs seen, 1 failed service"},
	} {
		if !slices.Contains(report.Facts(one), want) {
			t.Errorf("facts = %+v, want %+v in it", report.Facts(one), want)
		}
	}
}

func TestCountsWhatNobodyReads(t *testing.T) {
	t.Parallel()

	one := full(t)
	one.ComparedWith = before(words.Day)

	for i := range 150 {
		one.Unread = append(one.Unread, server.Unread{What: strconv.Itoa(i), Why: noAnswer})
		one.Changes = append(one.Changes, server.Change{Text: "x"})
		one.Findings = append(one.Findings, server.Finding{Level: server.Notice, Text: "y"})
	}

	text := (&report.Report{Servers: []*server.Server{one}}).Text(false)
	for _, want := range []string{"and 131 more: no answer\n", "changed       and 50 other things\n", "notice        and 52 others\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestCountsTheServers(t *testing.T) {
	t.Parallel()

	servers := []*server.Server{
		{Name: "a", Failure: noAnswer, Advice: "look"},
		{Name: "b", Reached: true, Failure: "it broke off", Login: &server.Login{}, System: &server.System{}},
		{Name: "c", Reached: true, Complete: true, Findings: []server.Finding{{Level: server.Notice}}},
		{Name: "d", Reached: true, Complete: true, Findings: []server.Finding{{Level: server.Notice}, {Level: server.Fault}}},
	}
	made := report.Report{Servers: servers}

	if got, want := made.Summary(), "4 servers, 1 not read, 1 read in part, 1 with a fault, 1 with a notice"; got != want {
		t.Errorf("Summary = %q, want %q", got, want)
	}

	if got := made.Incomplete(); len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Errorf("Incomplete = %+v", got)
	}

	text := (&report.Report{Servers: servers[:2]}).Text(true)
	if !strings.Contains(text, "\x1b[31mnot read      \x1b[0mno answer\n                look\n") || !strings.Contains(text, "it broke off\n") {
		t.Errorf("Text = %q", text)
	}
}

func TestTheDocumentCanBeReadAgain(t *testing.T) {
	t.Parallel()

	made := report.Report{Format: report.Format, Made: now(), Servers: []*server.Server{full(t)}}

	first, err := made.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}

	var again report.Report
	if err = json.Unmarshal(first, &again); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	second, err := again.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Errorf("a document changes when it is read and written: %s\n%s", first, second)
	}

	if !strings.HasPrefix(string(first), "{\n  \"format\": "+strconv.Itoa(report.Format)) {
		t.Errorf("the document starts with %q", first[:40])
	}
}
