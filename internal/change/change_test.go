package change_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/change"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const (
	ops     = "ops"
	web     = "web"
	running = "running"
	tcp     = "tcp"
	job     = "/srv/run"
	digits  = "SHA256:1"

	home       = "127.0.0.1"
	everywhere = "0.0.0.0"
)

func now() time.Time {
	return time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
}

func at(ago time.Duration) *time.Time {
	moment := now().Add(-ago)

	return &moment
}

func base() *server.Server {
	return &server.Server{
		Login:  &server.Login{User: ops},
		Clock:  &server.Clock{Server: now(), Here: now(), BootID: "a", BootedAt: at(9 * words.Day)},
		System: &server.System{Name: "Debian 12.7", Kernel: "6.1.0-26"},
		Updates: &server.Updates{Waiting: []server.Update{
			{Name: "bash", Available: "2"}, {Name: "curl", Available: "2"},
		}},
		Restart: &server.Restart{},
		Certificates: []*server.Certificate{
			{Names: []string{"shop"}, Fingerprint: "1"}, {Names: []string{"old"}, Fingerprint: "2"},
		},
		FailedUnits: []server.Unit{{Name: "a.service"}},
		Jobs:        []server.Job{{Name: "restic.timer"}, {Name: job, When: "5 1 * * *", User: web}},
		Disks:       []server.Disk{{Mount: "/", Used: 60, Available: 40}, {Mount: "/old"}},
		Containers: []server.Container{
			{Name: web, Image: "nginx:1", State: running}, {Name: "db", Image: "pg", State: running, Built: at(9 * words.Day)}, {Name: "gone"},
		},
		Ports: []server.Port{
			{Port: 22, Protocol: tcp, Open: true},
			{Port: 25, Protocol: tcp, Open: true},
			{Port: 5432, Protocol: tcp, Open: true, Addresses: []string{"10.0.0.1"}},
			{Port: 40000, Protocol: tcp, Addresses: []string{home}},
		},
		Users: []server.User{
			{Name: ops, Admin: []string{"sudo"}, Password: "set", Keys: []server.Key{{Fingerprint: digits, Comment: "a"}}},
			{Name: "left"},
			{Name: "hidden", Keys: nil},
		},
		SSH: &server.SSH{Root: "no", Limits: []string{"allowusers ops"}},
	}
}

func expect(t *testing.T, before, after *server.Server, want ...string) {
	t.Helper()

	changes := change.Between(before, after)
	got := make([]string, 0, len(changes))

	for _, one := range changes {
		got = append(got, string(one.Topic)+": "+one.Text)
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFindsNothingInTheSameServer(t *testing.T) {
	t.Parallel()

	expect(t, base(), base())

	after := base()
	after.Disks[0] = server.Disk{Mount: "/", Used: 69, Available: 31}
	after.Ports = append(after.Ports, server.Port{Port: 44091, Protocol: tcp})
	expect(t, base(), after)
}

func TestFindsWhatChanged(t *testing.T) {
	t.Parallel()

	after := base()
	after.Clock.BootID, after.Clock.BootedAt = "b", at(3*time.Hour)
	after.System = &server.System{Name: "Debian 12.8", Kernel: "6.1.0-28"}
	after.Updates.Waiting = []server.Update{{Name: "curl", Available: "3", Security: true}, {Name: "vim", Available: "1"}}
	after.Restart.Needed = true
	after.Certificates = []*server.Certificate{
		{Names: []string{"shop"}, Fingerprint: "3", Ends: now().Add(90 * words.Day)}, {Names: []string{"new"}, Fingerprint: "4"},
	}
	after.FailedUnits = []server.Unit{{Name: "b.service"}}
	after.Jobs = []server.Job{{Name: "restic.timer"}, {Name: job, When: "5 2 * * *", User: web}}
	after.Disks = []server.Disk{{Mount: "/", Used: 70, Available: 30, ReadOnly: true}, {Mount: "/new"}}
	after.Containers = []server.Container{
		{Name: web, Image: "nginx:2", State: "exited"}, {Name: "db", Image: "pg", State: running, Built: at(words.Day)}, {Name: "added"},
	}
	after.Ports = []server.Port{
		{Port: 22, Protocol: tcp, Open: true},
		{Port: 5432, Protocol: tcp, Open: true, Addresses: []string{everywhere}},
		{Port: 8080, Protocol: tcp, Addresses: []string{home}},
		{Port: 40000, Protocol: tcp, Open: true, Addresses: []string{everywhere}},
		{Port: 51820, Protocol: "udp", Open: true},
	}
	after.Users = []server.User{
		{Name: ops, Password: "locked", Expired: true, Keys: []server.Key{{Fingerprint: "SHA256:2"}}},
		{Name: "came", Admin: []string{"sudo for some commands"}},
		{Name: "hidden", Admin: []string{"root"}, Keys: []server.Key{}},
	}
	after.SSH = &server.SSH{Root: "yes", Passwords: true}

	expect(t, base(), after,
		"support: it runs Debian 12.8 instead of Debian 12.7",
		"restart: it runs kernel 6.1.0-28 instead of 6.1.0-26",
		"restart: it was restarted 3 hours ago",
		"updates: 1 package no longer waiting",
		"updates: 2 new updates, 1 for security",
		"restart: a restart became needed",
		"certificates: shop was replaced and ends on 2027-03-27",
		"certificates: new certificate new",
		"certificates: certificate old is gone",
		"jobs: b.service failed",
		"jobs: a.service is no longer failed",
		"jobs: new job /srv/run, 5 2 * * *, web",
		"jobs: job /srv/run, 5 1 * * *, web is gone",
		"disk: / went from 60% to 70%",
		"disk: / can no longer be written",
		"disk: /new is new",
		"disk: /old is gone",
		"containers: web is exited instead of running",
		"containers: web runs nginx:2 instead of nginx:1",
		"containers: db has another build of pg",
		"containers: new container added",
		"containers: container gone is gone",
		"ports: 5432/tcp listens on 0.0.0.0 instead of 10.0.0.1",
		"ports: 8080/tcp was opened, for the server itself",
		"ports: 40000/tcp listens on 0.0.0.0 instead of 127.0.0.1",
		"ports: 51820/udp was opened",
		"ports: 25/tcp was closed",
		"users: ops is no longer an administrator by sudo",
		"users: the password of ops is locked instead of set",
		"users: the account of ops is expired",
		"users: ops has a new key SHA256:2",
		"users: ops lost the key SHA256:1 a",
		"users: came may log in",
		"users: hidden is an administrator by root",
		"users: the keys of hidden were not read the last time",
		"users: left may no longer log in",
		"users: came may use sudo for some commands",
		"users: passwords are now allowed over SSH",
		"users: the login of root over SSH is now yes instead of no",
		"users: SSH now has no list of users instead of allowusers ops")

	back := base()
	back.Updates.Waiting = append(back.Updates.Waiting, server.Update{Name: "x"})
	before := base()
	before.Restart.Needed = true
	before.SSH.Passwords = true
	expect(t, before, back, "updates: 1 new update", "restart: a restart is no longer needed", "users: passwords are now not allowed over SSH")
}

func TestSaysWhatWasNotReadTheLastTime(t *testing.T) {
	t.Parallel()

	empty := &server.Server{Login: &server.Login{User: ops}, System: base().System}
	expect(t, base(), empty)
	expect(t, empty, base(),
		"updates: updates were not read the last time",
		"restart: the need for a restart was not read the last time",
		"certificates: certificates were not read the last time",
		"jobs: failed services were not read the last time",
		"jobs: jobs were not read the last time",
		"disk: disks were not read the last time",
		"containers: containers were not read the last time",
		"ports: ports were not read the last time",
		"users: users were not read the last time",
		"users: settings of SSH were not read the last time")

	other := base()
	other.Login = &server.Login{User: "root", Root: true}
	other.Users = nil
	other.System.Name = "Debian 13"
	expect(t, base(), other)

	if change.Comparable(base(), other) || !change.Comparable(base(), base()) {
		t.Error("only answers to the same user can be compared")
	}
}

func TestDoesNotCallSomethingGoneThatCouldNotBeRead(t *testing.T) {
	t.Parallel()

	after := base()
	after.Certificates = []*server.Certificate{}
	after.Jobs = []server.Job{}
	after.Containers = []server.Container{}
	after.Updates.Waiting = nil
	after.Unread = []server.Unread{
		{Topic: server.TopicCertificates, What: "certificate of port 443"},
		{Topic: server.TopicJobs, What: "timers"},
		{Topic: server.TopicContainers, What: "containers of podman"},
		{Topic: server.TopicUpdates, What: "list of packages x"},
	}
	expect(t, base(), after)

	before := base()
	before.Unread = after.Unread
	expect(t, before, after,
		"updates: 2 packages no longer waiting",
		"certificates: certificate shop is gone",
		"certificates: certificate old is gone",
		"jobs: job restic.timer is gone",
		"jobs: job /srv/run, 5 1 * * *, web is gone",
		"containers: container web is gone",
		"containers: container db is gone",
		"containers: container gone is gone")

	fixed := base()
	fixed.Containers = append(fixed.Containers, server.Container{Name: web, Owner: ops})
	expect(t, before, fixed, "containers: new container web of ops, or it was not read the last time")
}

func user(admin, rules string, allowed bool, keys ...server.Key) *server.Server {
	one := base()
	one.Users = []server.User{{Name: ops, Admin: slices.DeleteFunc(strings.Split(admin, ", "), func(way string) bool { return way == "" }), Rules: rules, SSHPassword: &allowed, Keys: keys}}

	return one
}

// Each of these is a way to more power that leaves the names of everything as they were.
func TestNoticesAChangeBehindTheSameName(t *testing.T) {
	t.Parallel()

	const some = "sudo for some commands"

	limited, other := server.Key{Fingerprint: digits, Limited: true, Digest: "a"}, server.Key{Fingerprint: digits, Limited: true, Digest: "b"}
	free := server.Key{Fingerprint: digits}

	expect(t, user(some, "a", false), user("sudo", "b", false), "users: ops is an administrator by sudo", "users: ops may no longer use sudo for some commands")
	expect(t, user(some, "a", false), user(some+", group docker", "a", false), "users: ops is an administrator by group docker")
	expect(t, user(some+", group docker", "a", false), user(some, "a", false), "users: ops is no longer an administrator by group docker")
	expect(t, user(some, "a", false), user(some, "b", false), "users: ops has other rules for sudo")
	expect(t, user("group wheel", "", false), user("sudo", "b", false), "users: ops is an administrator by sudo, or it was not read the last time")
	expect(t, user("sudo", "b", false), user("group wheel", "", false))
	expect(t, user("", "a", false), user("", "a", true), "users: a password over SSH is now allowed for ops")
	expect(t, user("", "a", false, limited), user("", "a", false, free), "users: the key SHA256:1 of ops has no limits anymore")
	expect(t, user("", "a", false, limited), user("", "a", false, limited, free), "users: the key SHA256:1 of ops has no limits anymore")
	expect(t, user("", "a", false, free), user("", "a", false, limited), "users: the key SHA256:1 of ops has limits now")
	expect(t, user("", "a", false, limited), user("", "a", false, other), "users: the key SHA256:1 of ops has other limits")
	expect(t, user("", "a", false, limited, free), user("", "a", false, free, limited))

	refused := user("", "a", false)
	refused.Users[0].SSHKey = new(false)

	taken := user("", "a", false)
	taken.Users[0].SSHKey = new(true)
	expect(t, refused, taken, "users: a key over SSH is now allowed for ops")

	everybody := user("", "a", true)
	everybody.SSH.Passwords = true
	expect(t, user("", "a", false), everybody, "users: passwords are now allowed over SSH")

	jobs := func(all ...server.Job) *server.Server {
		one := base()
		one.Jobs = all

		return one
	}
	run := func(digest string) server.Job {
		return server.Job{Kind: "cron", Name: job, When: "@daily", User: web, Digest: digest}
	}
	script := func(digest string) server.Job {
		return server.Job{Kind: "script", Name: "clean", When: "daily", Digest: digest}
	}

	expect(t, jobs(run("a")), jobs(run("b")), "jobs: job /srv/run, @daily, web has other arguments")
	expect(t, jobs(run("a")), jobs(run("a"), run("b")), "jobs: job /srv/run, @daily, web is there 2 times instead of 1")
	expect(t, jobs(run("a"), run("b")), jobs(run("b"), run("a")))
	expect(t, jobs(script("a")), jobs(script("b")), "jobs: job clean, daily has other contents")
	expect(t, jobs(script("a")), jobs(script("")))

	before, after := base(), base()
	before.Ports[0].Program, after.Ports[0].Program = "sshd", "nc"
	expect(t, before, after, "ports: 22/tcp is nc instead of sshd")
}

func TestComparesHugeListsInTime(t *testing.T) {
	t.Parallel()

	const count = 20_000

	build := func(prefix string) *server.Server {
		one := base()

		for i := range count {
			name := prefix + strconv.Itoa(i)
			one.Updates.Waiting = append(one.Updates.Waiting, server.Update{Name: name})
			one.Certificates = append(one.Certificates, &server.Certificate{Names: []string{name}, Fingerprint: name})
			one.FailedUnits = append(one.FailedUnits, server.Unit{Name: name})
			one.Jobs = append(one.Jobs, server.Job{Name: name})
			one.Containers = append(one.Containers, server.Container{Name: name})
			one.Users = append(one.Users, server.User{Name: name}, server.User{Name: strconv.Itoa(i), Keys: []server.Key{{Fingerprint: name}}})
			one.Ports = append(one.Ports, server.Port{Port: i, Protocol: name, Open: true})
			one.Unread = append(one.Unread, server.Unread{What: name})
		}

		return one
	}

	started := time.Now()

	if changes := change.Between(build("a"), build("b")); len(changes) < 12*count {
		t.Errorf("%d changes, want one for everything", len(changes))
	}

	if spent := time.Since(started); spent > time.Minute {
		t.Errorf("it took %s", spent)
	}
}

func TestSurvivesAnAnswerWithHoles(t *testing.T) {
	t.Parallel()

	after := base()
	after.Clock = nil
	after.Certificates[0].Fingerprint = "9"
	expect(t, base(), after, "certificates: shop was replaced and ends on 0001-01-01")
	expect(t, after, base(), "certificates: shop was replaced and ends on 0001-01-01")

	twice := base()
	twice.Ports = append(twice.Ports, twice.Ports[0])
	expect(t, twice, twice)
}

func TestARestartOfTheHostIsNotOneOfTheContainer(t *testing.T) {
	t.Parallel()

	before, after := base(), base()
	after.System.Container = "lxc"
	after.Clock.BootID = "b"
	expect(t, before, after)
}
