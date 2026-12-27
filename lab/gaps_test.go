//go:build lab

package lab_test

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

// look reads the server as root only.
func (m machine) look(t *testing.T, arguments ...string) *server.Server {
	t.Helper()

	command := m.fleetnote(append([]string{"--json"}, append(arguments, "root")...)...)

	var stderr strings.Builder

	command.Stderr = &stderr

	output, err := command.Output()

	var made report.Report
	if json.Unmarshal(output, &made) != nil || len(made.Servers) != 1 {
		t.Fatalf("fleetnote: %v\n%s%s", err, output, stderr.String())
	}

	return made.Servers[0]
}

func whys(one *server.Server) []string {
	found := make([]string, 0, len(one.Unread))
	for _, unread := range one.Unread {
		found = append(found, unread.What+": "+unread.Why)
	}

	return found
}

// says fails when nothing that was not read has both words in it.
func says(t *testing.T, one *server.Server, what, why string) {
	t.Helper()

	if !slices.ContainsFunc(one.Unread, func(unread server.Unread) bool {
		return strings.Contains(unread.What, what) && strings.Contains(unread.Why, why)
	}) {
		t.Errorf("nothing says about %q that %q: %q", what, why, whys(one))
	}
}

// changes are the small ones that leave every name as it was, and each of them gives somebody more power.
func changes(t *testing.T, m machine) {
	m.look(t)

	power, ruled := "erin is an administrator by sudo", "ruled has other rules for sudo"
	if strings.Contains(m.truth(t, "sudo -n -l -U erin || true"), "targetpw") {
		power, ruled = "erin has other rules for sudo", "ruled may use sudo with the password of root"
	}

	if again := m.look(t); len(again.Changes) > 0 {
		t.Errorf("a second look at the same server says %+v", again.Changes)
	}

	m.truth(t, `
		sed -i 's/ruled ALL=.*/ruled ALL=(ALL) ALL/; s/^TEAM.*/TEAM ALL=(ALL) ALL/' /etc/sudoers.d/ruled /etc/sudoers-of-others
		sed -i 's/^from=[^ ]* very-secret[^"]*" //; s/^from="10.0.0.1",command="[^"]*" //' ~ops/.ssh/authorized_keys
		awk 'NR == 1 { print $1, $2, "last" }' ~carl/.ssh/authorized_keys >> ~carl/.ssh/authorized_keys
		sed -i 's/very-secret-3/very-secret-4/' /etc/cron.d/lab
		sed -i 's/127.0.0.1:8080/0.0.0.0:8080/' /etc/nginx/nginx.conf
		mkdir -p /etc/cron.daily /etc/periodic/daily
		systemctl restart nginx 2> /dev/null || { nginx -s stop; sleep 2; nginx; }
		sleep 2`)

	one := m.look(t)

	texts := make([]string, 0, len(one.Changes))
	for _, change := range one.Changes {
		texts = append(texts, change.Text)
	}

	all := strings.Join(texts, "\n")
	for _, want := range []string{
		"8080/tcp listens on 0.0.0.0 instead of 127.0.0.1", power, ruled,
		" of ops has other limits", "carl has a new key ", "job /usr/bin/true, 7 5 * * 1, root has other arguments",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("nothing says %q:\n%s", want, all)
		}
	}

	// Some rules for safe servers close this folder.
	m.truth(t, "chmod 700 /etc/cron.d")

	_, ops, _ := m.read(t)
	says(t, ops, "crontabs in /etc/cron.d", "it needs root")
}

// silentPort stops the web server without closing its port, and fleetnote asks it for more than fifty names.
func silentPort(t *testing.T, m machine) {
	m.truth(t, "pkill -STOP nginx")
	defer m.truth(t, "pkill -CONT nginx")

	started := time.Now()
	one := m.look(t)

	if spent := time.Since(started); spent > 45*time.Second {
		t.Errorf("it took %s", spent)
	}

	if !one.Complete || one.Users == nil || one.Ports == nil || one.Containers == nil && len(one.Unread) == 0 {
		t.Errorf("a port that says nothing costs a part of the report: %s", one.Failure)
	}

	says(t, one, "certificate of port 443", "")
}

// gaps takes away what makes a list of packages whole.
func gaps(t *testing.T, m machine) {
	m.truth(t, "if command -v apt-get > /dev/null; then apt-get update > /dev/null 2>&1; fi")

	listed := m.look(t).Updates
	if listed == nil {
		return
	}

	// A refresh itself takes some seconds.
	const slack = 10 * time.Second

	expect := func(when, missing string) {
		t.Helper()

		one := m.look(t)
		if one.Updates == nil || !slices.ContainsFunc(one.Updates.Missing, func(name string) bool { return strings.Contains(name, missing) }) {
			t.Errorf("%s: updates = %+v, %q", when, one.Updates, whys(one))

			return
		}

		if one.Updates.ListedAt == nil || one.Updates.ListedAt.Sub(*listed.ListedAt).Abs() > slack {
			t.Errorf("%s the list is of %v instead of %v", when, one.Updates.ListedAt, listed.ListedAt)
		}

		if text, err := json.Marshal(one); err != nil || strings.Contains(string(text), "very-secret") {
			t.Errorf("%s a secret is in the report: %s", when, text)
		}

		if text, _ := m.fleetnote("root").Output(); strings.Contains(string(text), "none waiting") || !strings.Contains(string(text), "missing, so more updates can be waiting") {
			t.Errorf("%s the report says\n%s", when, text)
		}
	}
	none := func(when string) {
		t.Helper()

		one := m.look(t)
		if one.Updates != nil {
			t.Errorf("%s: updates = %+v", when, one.Updates)
		}

		says(t, one, "updates", "the server has no source of packages")
	}

	// Every mirror is out of reach for this.
	const offline = "sleep 15; apt-get -o Acquire::Retries=0 -o Acquire::http::Proxy=http://127.0.0.1:9 -o Acquire::https::Proxy=http://127.0.0.1:9 update > /dev/null 2>&1 || true"

	switch listed.Manager {
	case "apt":
		m.truth(t, offline)

		if one := m.look(t); one.Updates == nil || one.Updates.ListedAt.Sub(*listed.ListedAt).Abs() > slack {
			t.Errorf("a refresh that failed made the list one of %+v instead of %v", one.Updates, listed.ListedAt)
		}

		m.truth(t, "echo 'deb http://nothing.invalid/very-secret-13/debian stable main' > /etc/apt/sources.list.d/nothing.list")
		m.truth(t, offline)
		expect("after a source that never answered", "nothing.invalid stable")
		m.truth(t, "rm /etc/apt/sources.list.d/*; rm -f /etc/apt/sources.list")
		none("without a source")
	case "dnf":
		m.truth(t, `printf '[nothing.invalid_very-secret-13]\nname=nothing\nbaseurl=http://nothing.invalid/\nenabled=1\nskip_if_unavailable=1\ngpgcheck=0\n' > /etc/yum.repos.d/nothing.repo`)
		expect("with a repository that may be skipped", "nothing")
		// This is what dnf config-manager makes of an address with a password.
		m.truth(t, `printf '[very-secret-16pk.example_x]\nname=created by dnf config-manager from https://me:very-secret-16@pk.example/x\nbaseurl=https://me:very-secret-16@pk.example/x\nenabled=1\nskip_if_unavailable=1\n' > /etc/yum.repos.d/made.repo`)
		expect("with a repository that is named after its address", "pk.example")
		m.truth(t, "mkdir /tmp/away; mv /etc/yum.repos.d/* /tmp/away")
		none("without a repository")
	case "apk":
		m.truth(t, "echo https://nothing.invalid/very-secret-13/main >> /etc/apk/repositories")
		expect("with a repository that never answered", "nothing.invalid")
		m.truth(t, ": > /etc/apk/repositories; rm -rf /etc/apk/repositories.d")
		none("without a repository")
	case "pacman":
		m.truth(t, `printf '[nothing]\nServer = http://nothing.invalid/\n' >> /etc/pacman.conf`)
		expect("with a repository that never answered", "nothing")
	}
}

// hostKeys goes to the server through the server, with a key that ssh does not know on the way.
func hostKeys(t *testing.T, m machine) {
	port := strings.Fields(shell(t, "sed", "-n", "s/^ *Port //p", filepath.Join(m.folder, "ssh")))[0]
	path := filepath.Join(m.folder, "jump")
	write(t, path, fmt.Sprintf(`Host hop
  Port %s
  UserKnownHostsFile /dev/null
Host far
  Port 22
  ProxyJump hop
  UserKnownHostsFile %s
Host *
  HostName 127.0.0.1
  User root
  IdentityFile %s
  IdentitiesOnly yes
  IdentityAgent none
  GlobalKnownHostsFile /dev/null
`, port, filepath.Join(m.folder, "known"), filepath.Join(m.folder, "key")))

	output, _ := exec.Command(m.binary, "--ssh-config", path, "--no-save", "far").CombinedOutput()
	if want := "ssh does not know the host key of hop, on the way to it"; !strings.Contains(string(output), want) {
		t.Errorf("the report does not say %q:\n%s", want, output)
	}
}

// silentSystemd takes the way to systemd and to the bus away, as when systemd has no memory left.
func silentSystemd(t *testing.T, m machine) {
	const sockets = "/run/systemd/private /run/dbus/system_bus_socket"

	m.truth(t, "for socket in "+sockets+"; do mv $socket $socket.away; done")
	defer m.truth(t, "for socket in "+sockets+"; do mv $socket.away $socket; done")

	m.leavesNothing(t, "with a systemd that does not answer", func() {
		one := m.look(t)
		if one.FailedUnits != nil {
			t.Errorf("failed services = %+v, though nobody could tell", one.FailedUnits)
		}

		says(t, one, "failed services", "systemd gave no answer")
		says(t, one, "timers", "systemd gave no answer")
	})
}
