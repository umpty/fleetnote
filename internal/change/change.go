// Package change tells what is different about a server since the last time.
package change

import (
	"fmt"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// Between returns the differences that a person would want to know, in the order of the report. What was not read
// both times is left out, because nobody knows whether it changed.
func Between(before, after *server.Server) []server.Change {
	list := &list{changes: []server.Change{}}

	if !Comparable(before, after) {
		return list.changes
	}

	list.system(before, after)
	list.updates(before.Updates, after.Updates)
	list.restart(before.Restart, after.Restart)
	list.certificates(before, after)
	list.units(before.FailedUnits, after.FailedUnits)
	list.jobs(before, after)
	list.disks(before.Disks, after.Disks)
	list.containers(before, after)
	list.ports(before.Ports, after.Ports)
	list.users(before.Users, after.Users)
	list.ssh(before.SSH, after.SSH)

	return list.changes
}

// Comparable reports whether both were read by the same user, who sees the same things.
func Comparable(before, after *server.Server) bool {
	return before.Login != nil && after.Login != nil && *before.Login == *after.Login
}

type list struct {
	changes []server.Change
}

func (l *list) addf(topic server.Topic, format string, values ...any) {
	l.changes = append(l.changes, server.Change{Topic: topic, Text: fmt.Sprintf(format, values...)})
}

// missing reports whether something about a topic could not be read now, and could the last time. What is gone from
// the list then may still be there.
func missing(before, after *server.Server, prefix string) bool {
	return slices.ContainsFunc(after.Unread, func(one server.Unread) bool {
		return strings.HasPrefix(one.What, prefix) && !slices.Contains(before.Unread, one)
	})
}

// index returns the elements by a name that is the same in both runs.
func index[T any](all []T, name func(*T) string) map[string]*T {
	found := make(map[string]*T, len(all))
	for i := range all {
		found[name(&all[i])] = &all[i]
	}

	return found
}

func (l *list) system(before, after *server.Server) {
	if before.System.Name != after.System.Name {
		l.addf(server.TopicSupport, "it runs %s instead of %s", after.System.Name, before.System.Name)
	}

	if before.System.Kernel != after.System.Kernel {
		l.addf(server.TopicRestart, "it runs kernel %s instead of %s", after.System.Kernel, before.System.Kernel)
	}

	old, now := before.Clock, after.Clock
	if old == nil || now == nil || old.BootID == now.BootID || now.BootedAt == nil || after.System.Container != "" {
		return
	}

	l.addf(server.TopicRestart, "it was restarted %s ago", words.Length(now.Server.Sub(*now.BootedAt)))
}

func (l *list) updates(before, after *server.Updates) {
	if before == nil || after == nil {
		return
	}

	names := func(one *server.Update) string { return one.Name }
	versions := func(one *server.Update) string { return one.Name + " " + one.Available }
	old, now := index(before.Waiting, names), index(after.Waiting, names)
	seen := index(before.Waiting, versions)
	waiting, urgent := 0, 0

	for name, one := range index(after.Waiting, versions) {
		if seen[name] == nil {
			waiting++

			if one.Security {
				urgent++
			}
		}
	}

	if gone := count(old, now); gone > 0 {
		l.addf(server.TopicUpdates, "%s no longer waiting", words.Count(gone, "package"))
	}

	text := words.Count(waiting, "new update")
	if urgent > 0 {
		text += fmt.Sprintf(", %d for security", urgent)
	}

	if waiting > 0 {
		l.addf(server.TopicUpdates, "%s", text)
	}
}

// count returns how many are only in the first.
func count(first, second map[string]*server.Update) int {
	only := 0

	for name := range first {
		if second[name] == nil {
			only++
		}
	}

	return only
}

func (l *list) restart(before, after *server.Restart) {
	switch {
	case before == nil || after == nil || before.Needed == after.Needed:
	case after.Needed:
		l.addf(server.TopicRestart, "a restart became needed")
	default:
		l.addf(server.TopicRestart, "a restart is no longer needed")
	}
}

func (l *list) certificates(before, after *server.Server) {
	if before.Certificates == nil || after.Certificates == nil {
		return
	}

	for _, one := range after.Certificates {
		switch {
		case hasPrint(before.Certificates, one):
		case hasName(before.Certificates, one):
			l.addf(server.TopicCertificates, "%s was replaced and ends in %s", one.Name(), words.Length(one.Ends.Sub(after.Clock.Here)))
		default:
			l.addf(server.TopicCertificates, "new certificate %s", one.Name())
		}
	}

	if missing(before, after, "certificate") {
		return
	}

	for _, one := range before.Certificates {
		if !hasName(after.Certificates, one) {
			l.addf(server.TopicCertificates, "certificate %s is gone", one.Name())
		}
	}
}

func hasPrint(all []*server.Certificate, one *server.Certificate) bool {
	return slices.ContainsFunc(all, func(other *server.Certificate) bool { return other.Fingerprint == one.Fingerprint })
}

func hasName(all []*server.Certificate, one *server.Certificate) bool {
	return slices.ContainsFunc(all, func(other *server.Certificate) bool { return other.Name() == one.Name() })
}

func (l *list) units(before, after []server.Unit) {
	name := func(one *server.Unit) string { return one.Name }

	l.both(server.TopicJobs, keys(before, name), keys(after, name), "%s failed", "%s is no longer failed")
}

// keys returns the names in the order of the list, each one once, and nothing for a list that was not read.
func keys[T any](all []T, name func(*T) string) []string {
	if all == nil {
		return nil
	}

	found := make([]string, 0, len(all))

	for i := range all {
		if key := name(&all[i]); !slices.Contains(found, key) {
			found = append(found, key)
		}
	}

	return found
}

// both adds what is new and what is gone, when both lists were read. An empty format leaves that half out.
func (l *list) both(topic server.Topic, before, after []string, isNew, isGone string) {
	if before == nil || after == nil {
		return
	}

	for _, one := range after {
		if isNew != "" && !slices.Contains(before, one) {
			l.addf(topic, isNew, one)
		}
	}

	for _, one := range before {
		if isGone != "" && !slices.Contains(after, one) {
			l.addf(topic, isGone, one)
		}
	}
}

func (l *list) jobs(before, after *server.Server) {
	name := func(one *server.Job) string {
		parts := []string{one.Name, one.When, one.User}

		return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), ", ")
	}

	gone := "job %s is gone"
	if missing(before, after, "crontab") || missing(before, after, "timers") {
		gone = ""
	}

	l.both(server.TopicJobs, keys(before.Jobs, name), keys(after.Jobs, name), "new job %s", gone)
}

func (l *list) disks(before, after []server.Disk) {
	const step = 10

	mount := func(one *server.Disk) string { return one.Mount }

	l.both(server.TopicDisk, keys(before, mount), keys(after, mount), "%s is new", "%s is gone")

	old := index(before, mount)

	for i := range after {
		one := &after[i]
		if known := old[one.Mount]; known != nil && abs(one.Percent()-known.Percent()) >= step {
			l.addf(server.TopicDisk, "%s went from %d%% to %d%%", one.Mount, known.Percent(), one.Percent())
		}
	}
}

func abs(number int) int {
	return max(number, -number)
}

func (l *list) containers(before, after *server.Server) {
	name := func(one *server.Container) string { return one.Name }

	gone := "container %s is gone"
	if missing(before, after, "containers") {
		gone = ""
	}

	l.both(server.TopicContainers, keys(before.Containers, name), keys(after.Containers, name), "new container %s", gone)

	old := index(before.Containers, name)

	for i := range after.Containers {
		one := &after.Containers[i]

		known := old[one.Name]
		if known == nil {
			continue
		}

		if known.State != one.State {
			l.addf(server.TopicContainers, "%s is %s instead of %s", one.Name, one.State, known.State)
		}

		if known.Image != one.Image {
			l.addf(server.TopicContainers, "%s runs %s instead of %s", one.Name, one.Image, known.Image)
		} else if known.Built != nil && one.Built != nil && !known.Built.Equal(*one.Built) {
			l.addf(server.TopicContainers, "%s has another build of %s", one.Name, one.Image)
		}
	}
}

const firstRandom = 32768

func (l *list) ports(before, after []server.Port) {
	name := func(one *server.Port) string {
		text := fmt.Sprintf("%d/%s", one.Port, one.Protocol)
		if !one.Open {
			text += " (local)"
		}

		return text
	}

	// A program that asks for any free port gets another one after each start.
	random := func(one server.Port) bool { return !one.Open && one.Port >= firstRandom }
	before = slices.DeleteFunc(slices.Clone(before), random)
	after = slices.DeleteFunc(slices.Clone(after), random)

	l.both(server.TopicPorts, keys(before, name), keys(after, name), "%s was opened", "%s was closed")
}

func (l *list) users(before, after []server.User) {
	name := func(one *server.User) string { return one.Name }

	l.both(server.TopicUsers, keys(before, name), keys(after, name), "%s may log in", "%s may no longer log in")

	if before == nil {
		return
	}

	old := index(before, name)

	for i := range after {
		one := &after[i]

		if known := old[one.Name]; known != nil {
			l.user(known, one)
		} else if one.Admin != "" {
			l.addf(server.TopicUsers, "%s is an administrator by %s", one.Name, one.Admin)
		}
	}
}

func (l *list) user(before, after *server.User) {
	switch {
	case before.Admin == after.Admin:
	case after.Admin == "":
		l.addf(server.TopicUsers, "%s is no longer an administrator", after.Name)
	default:
		l.addf(server.TopicUsers, "%s is an administrator by %s", after.Name, after.Admin)
	}

	if before.Password != "" && after.Password != "" && before.Password != after.Password {
		l.addf(server.TopicUsers, "the password of %s is %s instead of %s", after.Name, after.Password, before.Password)
	}

	line := func(one *server.Key) string {
		return strings.TrimSpace(one.Fingerprint + " " + one.Comment)
	}

	l.both(server.TopicUsers, keys(before.Keys, line), keys(after.Keys, line),
		after.Name+" has a new key %s", after.Name+" lost the key %s")
}

func (l *list) ssh(before, after *server.SSH) {
	if before == nil || after == nil {
		return
	}

	if before.Passwords != after.Passwords {
		state := "not allowed"
		if after.Passwords {
			state = "allowed"
		}

		l.addf(server.TopicUsers, "passwords are now %s over SSH", state)
	}

	if before.Root != after.Root {
		l.addf(server.TopicUsers, "the login of root over SSH is now %s instead of %s", after.Root, before.Root)
	}
}
