//go:build lab

package lab_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// These differ after any login over SSH, or by themselves. Everything else that differs after a run is a fault.
var allowed = map[string]*regexp.Regexp{
	"the system keeps a record of each login": regexp.MustCompile(
		`^file (/var/log/(wtmp|btmp|lastlog|auth\.log|secure|syslog|messages|cron|audit/audit\.log)|/var/lib/(lastlog|wtmpdb)(/.*)?|/run/utmp|/run/lastlog.*)$`,
	),
	"rsyslog remembers how far it read the journal":                         regexp.MustCompile(`^file /var/(lib|spool)/rsyslog(/imjournal\.state)?$`),
	"the greeting is made again at each login, and that touches its folder": regexp.MustCompile(`^file (/run(/motd\.dynamic)?|/var/lib/landscape/landscape-sysinfo\.cache)$`),
	"the journal gets a line for each login":                                regexp.MustCompile(`^file /(var|run)/log/journal(/.*)?$`),
	"systemd keeps the state of sessions and of its clock in files": regexp.MustCompile(
		`^file (/run/systemd/(sessions|users|units|transient|journal|seats|propagate)(/.*)?|/run/user(/.*)?|/var/lib/systemd/(timesync(/clock)?|timers(/.*)?|linger))$`,
	),
	"each login is a session": regexp.MustCompile(`^(group user\.slice/user-\d+\.slice/|unit )session-\w+\.scope$`),
	"the clock and the network keep their state": regexp.MustCompile(
		`^file (/var/lib/(chrony|NetworkManager|dhcpcd|dhcp)|/run/(NetworkManager|chrony|chrony-dhcp|systemd/(netif|timesync|resolve)))(/.*)?$`,
	),
	"the terminal of the one who looks":                     regexp.MustCompile(`^file /dev/(pts(/.*)?|ptmx|null|tty|console|ttyS0)$`),
	"systemd replaces the workers that answered at a login": regexp.MustCompile(`^process .* systemd-(userwork|nsresourcework): `),
}

// A login starts these for a user, and they end some seconds after it.
var ofLogins = regexp.MustCompile(`^(unit (user@|user-runtime-dir@|user-|run-user-|session-)|group user\.slice/)`)

// picture lists every file with its times, every process, and every service and group of processes.
func (m machine) picture(t *testing.T) map[string]string {
	t.Helper()

	text := m.truth(t, `
		mine=$(awk '{ sub(/^.*\) /, ""); print $4 }' /proc/$$/stat)
		session=$(grep -o 'session-.*[.]scope' /proc/$$/cgroup | tail -n 1)
		find / \( -path /proc -o -path /sys \) -prune -o -printf 'file %p\t%y %m %U:%G %s bytes, written %TT, changed %CT %CD\n' 2> /dev/null
		for process in /proc/[0-9]*; do
			line=$(tr '\0\n' '  ' < "$process/cmdline") 2> /dev/null
			[ -n "$line" ] || continue
			if [ -n "$session" ] && grep -q "$session" "$process/cgroup"; then continue; fi
			awk -v line="$line" -v mine="$mine" '{ id = $1; sub(/^.*\) /, ""); if ($4 != mine) print "process " id " since " $20 "\t" line }' "$process/stat"
		done 2> /dev/null
		find /sys/fs/cgroup -type d -printf 'group %P\tthere\n' 2> /dev/null
		if [ -S /run/systemd/private ]; then
			systemctl list-units --state=active,activating,failed --plain --no-legend --no-pager --full | awk '{ print "unit " $1 "\t" $3 " " $4 }'
		fi
		true`)

	found := map[string]string{}

	for line := range strings.Lines(text) {
		name, state, valid := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if valid {
			found[name] = state
		}
	}

	if len(found) < 1000 {
		t.Fatalf("the picture of the server has %d lines only", len(found))
	}

	return found
}

// differences returns what is not the same and not on the list. A login that ends takes its groups and units with it.
func differences(before, after map[string]string) []string {
	var found []string

	add := func(name, text string) {
		for _, pattern := range allowed {
			if pattern.MatchString(name) || pattern.MatchString(name+" "+text) {
				return
			}
		}

		found = append(found, name+" "+text)
	}

	for name, state := range after {
		if old, known := before[name]; !known {
			add(name, "is new: "+state)
		} else if old != state {
			add(name, "was "+old+" and became "+state)
		}
	}

	for name, state := range before {
		if _, known := after[name]; !known {
			add(name, "is gone: "+state)
		}
	}

	slices.Sort(found)

	return found
}

// leavesNothing fails when a run changed anything on the server. What a login makes gets time to go away again.
func (m machine) leavesNothing(t *testing.T, when string, run func()) {
	t.Helper()

	// It ends by itself a minute after somebody asked it, and may not do that in between.
	m.truth(t, "systemctl stop systemd-hostnamed 2> /dev/null || true")

	before := m.quiet(t)

	run()

	// A service that a question started can be gone again before the login is.
	started := slices.DeleteFunc(differences(before, m.picture(t)), func(line string) bool {
		return !strings.Contains(line, ".service") || !strings.Contains(line, " is new: ") || ofLogins.MatchString(line)
	})
	if len(started) > 0 {
		t.Errorf("%s, a run started\n%s\nand the journal says\n%s", when, strings.Join(started, "\n"),
			m.truth(t, "journalctl --no-pager --since -1min 2> /dev/null | tail -n 80"))
	}

	var left []string

	for deadline := time.Now().Add(time.Minute); ; time.Sleep(3 * time.Second) {
		left = differences(before, m.picture(t))
		if len(left) == 0 {
			t.Logf("%s, a run left nothing among %d files, processes and services", when, len(before))

			return
		}

		if time.Now().After(deadline) {
			break
		}
	}

	t.Errorf("%s, a run left this on the server:\n%s", when, strings.Join(left[:min(len(left), 60)], "\n"))
}

// quiet waits until the server changes nothing by itself for longer than a session, or a service that nobody asks, stays.
func (m machine) quiet(t *testing.T) map[string]string {
	t.Helper()

	before := m.picture(t)

	for deadline := time.Now().Add(5 * time.Minute); ; {
		time.Sleep(35 * time.Second)

		after := m.picture(t)

		left := differences(before, after)
		if len(left) == 0 {
			return after
		}

		if time.Now().After(deadline) {
			t.Fatalf("the server does not come to rest: %s", strings.Join(left[:min(len(left), 20)], "\n"))
		}

		before = after
	}
}

func binary(t *testing.T, folder string) string {
	t.Helper()

	// Another version, to see that these tests notice what it does wrong.
	if other := os.Getenv("LAB_FLEETNOTE"); other != "" {
		return other
	}

	path := folder + "/fleetnote"
	shell(t, "go", "build", "-o", path, "../cmd/fleetnote")

	return path
}
