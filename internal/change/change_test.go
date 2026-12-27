package change_test

import (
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
		Jobs:        []server.Job{{Name: "restic.timer"}, {Name: "/srv/run", When: "5 1 * * *", User: web}},
		Disks:       []server.Disk{{Mount: "/", Used: 60, Available: 40}, {Mount: "/old"}},
		Containers: []server.Container{
			{Name: web, Image: "nginx:1", State: running}, {Name: "db", Image: "pg", State: running, Built: at(9 * words.Day)}, {Name: "gone"},
		},
		Ports: []server.Port{{Port: 22, Protocol: tcp, Open: true}, {Port: 5432, Protocol: tcp}},
		Users: []server.User{
			{Name: ops, Admin: "sudo", Password: "set", Keys: []server.Key{{Fingerprint: "SHA256:1", Comment: "a"}}},
			{Name: "left"},
			{Name: "hidden", Keys: nil},
		},
		SSH: &server.SSH{Root: "no"},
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
	after.Jobs = []server.Job{{Name: "restic.timer"}, {Name: "/srv/run", When: "5 2 * * *", User: web}}
	after.Disks = []server.Disk{{Mount: "/", Used: 70, Available: 30}, {Mount: "/new"}}
	after.Containers = []server.Container{
		{Name: web, Image: "nginx:2", State: "exited"}, {Name: "db", Image: "pg", State: running, Built: at(words.Day)}, {Name: "added"},
	}
	after.Ports = []server.Port{{Port: 22, Protocol: tcp, Open: true}, {Port: 5432, Protocol: tcp, Open: true}, {Port: 51820, Protocol: "udp", Open: true}}
	after.Users = []server.User{
		{Name: ops, Password: "locked", Keys: []server.Key{{Fingerprint: "SHA256:2"}}},
		{Name: "came", Admin: "group sudo"},
		{Name: "hidden", Admin: "root", Keys: []server.Key{}},
	}
	after.SSH = &server.SSH{Root: "yes", Passwords: true}

	expect(t, base(), after,
		"support: it runs Debian 12.8 instead of Debian 12.7",
		"restart: it runs kernel 6.1.0-28 instead of 6.1.0-26",
		"restart: it was restarted 3 hours ago",
		"updates: 1 package no longer waiting",
		"updates: 2 new updates, 1 for security",
		"restart: a restart became needed",
		"certificates: shop was replaced and ends in 90 days",
		"certificates: new certificate new",
		"certificates: certificate old is gone",
		"jobs: b.service failed",
		"jobs: a.service is no longer failed",
		"jobs: new job /srv/run, 5 2 * * *, web",
		"jobs: job /srv/run, 5 1 * * *, web is gone",
		"disk: /new is new",
		"disk: /old is gone",
		"disk: / went from 60% to 70%",
		"containers: new container added",
		"containers: container gone is gone",
		"containers: web is exited instead of running",
		"containers: web runs nginx:2 instead of nginx:1",
		"containers: db has another build of pg",
		"ports: 5432/tcp was opened",
		"ports: 51820/udp was opened",
		"ports: 5432/tcp (local) was closed",
		"users: came may log in",
		"users: left may no longer log in",
		"users: ops is no longer an administrator",
		"users: the password of ops is locked instead of set",
		"users: ops has a new key SHA256:2",
		"users: ops lost the key SHA256:1 a",
		"users: came is an administrator by group sudo",
		"users: hidden is an administrator by root",
		"users: passwords are now allowed over SSH",
		"users: the login of root over SSH is now yes instead of no")

	back := base()
	back.Updates.Waiting = append(back.Updates.Waiting, server.Update{Name: "x"})
	before := base()
	before.Restart.Needed = true
	before.SSH.Passwords = true
	expect(t, before, back, "updates: 1 new update", "restart: a restart is no longer needed", "users: passwords are now not allowed over SSH")
}

func TestSaysNothingAboutWhatWasNotRead(t *testing.T) {
	t.Parallel()

	empty := &server.Server{Login: &server.Login{User: ops}, System: base().System}
	expect(t, base(), empty)
	expect(t, empty, base())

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
	after.Unread = []server.Unread{{What: "certificate of port 443"}, {What: "timers"}, {What: "containers of podman"}}
	expect(t, base(), after)

	before := base()
	before.Unread = after.Unread
	expect(t, before, after,
		"certificates: certificate shop is gone",
		"certificates: certificate old is gone",
		"jobs: job restic.timer is gone",
		"jobs: job /srv/run, 5 1 * * *, web is gone",
		"containers: container web is gone",
		"containers: container db is gone",
		"containers: container gone is gone")
}

func TestARestartOfTheHostIsNotOneOfTheContainer(t *testing.T) {
	t.Parallel()

	before, after := base(), base()
	after.System.Container = "lxc"
	after.Clock.BootID = "b"
	expect(t, before, after)
}
