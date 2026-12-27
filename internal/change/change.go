// Package change tells what is different about a server since the last time.
package change

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// Between returns the differences that a person would want to know, in the order of the report. What was not read now
// is left out, because it stands among what was not read.
func Between(before, after *server.Server) []server.Change {
	list := &list{
		changes: []server.Change{}, before: before, after: after, missedNow: missed(after, before), missedThen: missed(before, after),
	}

	if !Comparable(before, after) {
		return list.changes
	}

	list.system()
	list.updates(before.Updates, after.Updates)
	list.restart(before.Restart, after.Restart)
	list.certificates()
	list.units()
	list.jobs()
	list.disks()
	list.containers()
	list.ports()
	list.users()
	list.ssh(before.SSH, after.SSH)

	return list.changes
}

// Comparable reports whether both were read by the same user, who sees the same things.
func Comparable(before, after *server.Server) bool {
	return before.Login != nil && after.Login != nil && *before.Login == *after.Login
}

type list struct {
	changes       []server.Change
	before, after *server.Server
	// These topics were read in part, now or the last time, and better the other time.
	missedNow, missedThen map[server.Topic]bool
}

func (l *list) addf(topic server.Topic, format string, values ...any) {
	l.changes = append(l.changes, server.Change{Topic: topic, Text: fmt.Sprintf(format, values...)})
}

// missed returns the topics of which a part was not read in one answer, and was in the other.
func missed(here, there *server.Server) map[server.Topic]bool {
	known := make(map[server.Unread]bool, len(there.Unread))
	for _, one := range there.Unread {
		known[one] = true
	}

	found := make(map[server.Topic]bool)

	for _, one := range here.Unread {
		if !known[one] {
			found[one.Topic] = true
		}
	}

	return found
}

// known reports whether something was read both times. When it was only read now, nobody knows what is new in it.
func known[T any](l *list, topic server.Topic, what string, before, after T, missing func(T) bool) bool {
	if missing(after) {
		return false
	}

	if missing(before) {
		l.addf(topic, "%s not read the last time", what)

		return false
	}

	return true
}

func noList[T any](list []T) bool {
	return list == nil
}

func nothing[T any](one *T) bool {
	return one == nil
}

func (l *list) system() {
	before, after := l.before, l.after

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
	if !known(l, server.TopicUpdates, "updates were", before, after, nothing) {
		return
	}

	seen, now := map[string]bool{}, map[string]bool{}
	for i := range before.Waiting {
		seen[before.Waiting[i].Name+" "+before.Waiting[i].Available] = true
	}

	waiting, urgent := 0, 0

	for i := range after.Waiting {
		one := &after.Waiting[i]
		now[one.Name] = true

		if !seen[one.Name+" "+one.Available] {
			waiting++

			if one.Security {
				urgent++
			}
		}
	}

	// A list that is missing now takes its updates with it.
	if gone := without(before.Waiting, now); gone > 0 && !l.missedNow[server.TopicUpdates] {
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

// without counts the packages that are not among the names.
func without(all []server.Update, names map[string]bool) int {
	left := map[string]bool{}

	for i := range all {
		if !names[all[i].Name] {
			left[all[i].Name] = true
		}
	}

	return len(left)
}

func (l *list) restart(before, after *server.Restart) {
	switch {
	case !known(l, server.TopicRestart, "the need for a restart was", before, after, nothing) || before.Needed == after.Needed:
	case after.Needed:
		l.addf(server.TopicRestart, "a restart became needed")
	default:
		l.addf(server.TopicRestart, "a restart is no longer needed")
	}
}

// table holds the elements of a list by their name, in the order of the list. Some lists have the same name twice.
type table[T any] struct {
	names []string
	named map[string][]*T
}

func tableOf[T any](all []T, name func(*T) string) table[T] {
	found := table[T]{named: make(map[string][]*T, len(all))}

	for i := range all {
		key := name(&all[i])
		if found.named[key] == nil {
			found.names = append(found.names, key)
		}

		found.named[key] = append(found.named[key], &all[i])
	}

	return found
}

// texts say what is new and what is gone.
type texts struct {
	isNew, isGone string
}

// compare adds what is new and what is gone, and calls same for the rest. What was not read is not called gone, and
// what could not be read the last time is not called new without saying so.
func compare[T any](l *list, topic server.Topic, before, after table[T], say texts, same func(name string, before, after []*T)) {
	hidden := ""
	if l.missedThen[topic] {
		hidden = ", or it was not read the last time"
	}

	for _, name := range after.names {
		if known := before.named[name]; known == nil {
			l.addf(topic, say.isNew+"%s", name, hidden)
		} else {
			same(name, known, after.named[name])
		}
	}

	if l.missedNow[topic] {
		return
	}

	for _, name := range before.names {
		if after.named[name] == nil {
			l.addf(topic, say.isGone, name)
		}
	}
}

func (l *list) certificates() {
	before, after := l.before.Certificates, l.after.Certificates
	if !known(l, server.TopicCertificates, "certificates were", before, after, noList) {
		return
	}

	prints := map[string]bool{}
	for _, one := range before {
		prints[one.Fingerprint] = true
	}

	name := func(one **server.Certificate) string { return (*one).Name() }

	compare(l, server.TopicCertificates, tableOf(before, name), tableOf(after, name),
		texts{"new certificate %s", "certificate %s is gone"},
		func(name string, _, after []**server.Certificate) {
			for _, one := range after {
				if !prints[(*one).Fingerprint] {
					l.addf(server.TopicCertificates, "%s was replaced and ends on %s", name, (*one).Ends.Format(time.DateOnly))
				}
			}
		})
}

func (l *list) units() {
	before, after := l.before.FailedUnits, l.after.FailedUnits
	if !known(l, server.TopicJobs, "failed services were", before, after, noList) {
		return
	}

	old, now := map[string]bool{}, map[string]bool{}
	for i := range before {
		old[before[i].Name] = true
	}

	for i := range after {
		now[after[i].Name] = true

		if !old[after[i].Name] {
			l.addf(server.TopicJobs, "%s failed", after[i].Name)
		}
	}

	for i := range before {
		if !now[before[i].Name] {
			l.addf(server.TopicJobs, "%s is no longer failed", before[i].Name)
		}
	}
}

func (l *list) jobs() {
	before, after := l.before.Jobs, l.after.Jobs
	if !known(l, server.TopicJobs, "jobs were", before, after, noList) {
		return
	}

	name := func(one *server.Job) string {
		parts := []string{one.Name, one.When, one.User}

		return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), ", ")
	}

	compare(l, server.TopicJobs, tableOf(before, name), tableOf(after, name),
		texts{"new job %s", "job %s is gone"},
		func(name string, before, after []*server.Job) {
			what := "other arguments"
			if after[0].Kind == "script" {
				what = "other contents"
			}

			digest := func(one *server.Job) string { return one.Digest }

			switch {
			case len(before) != len(after):
				l.addf(server.TopicJobs, "job %s is there %s instead of %d", name, words.Count(len(after), "time"), len(before))
			case differs(before, after, digest):
				l.addf(server.TopicJobs, "job %s has %s", name, what)
			}
		})
}

// differs compares two lists without their order. An empty value is one that was not read.
func differs[T any](before, after []*T, value func(*T) string) bool {
	old, now := make([]string, len(before)), make([]string, len(after))
	for i, one := range before {
		old[i] = value(one)
	}

	for i, one := range after {
		now[i] = value(one)
	}

	if slices.Contains(old, "") != slices.Contains(now, "") {
		return false
	}

	slices.Sort(old)
	slices.Sort(now)

	return !slices.Equal(old, now)
}

func (l *list) disks() {
	const step = 10

	before, after := l.before.Disks, l.after.Disks
	if !known(l, server.TopicDisk, "disks were", before, after, noList) {
		return
	}

	mount := func(one *server.Disk) string { return one.Mount }

	compare(l, server.TopicDisk, tableOf(before, mount), tableOf(after, mount), texts{"%s is new", "%s is gone"},
		func(name string, before, after []*server.Disk) {
			old, now := before[0], after[0]
			if abs(now.Percent()-old.Percent()) >= step {
				l.addf(server.TopicDisk, "%s went from %d%% to %d%%", name, old.Percent(), now.Percent())
			}

			if now.ReadOnly != old.ReadOnly {
				word := map[bool]string{true: "no longer", false: "now"}[now.ReadOnly]
				l.addf(server.TopicDisk, "%s can %s be written", name, word)
			}
		})
}

func abs(number int) int {
	return max(number, -number)
}

func (l *list) containers() {
	before, after := l.before.Containers, l.after.Containers
	if !known(l, server.TopicContainers, "containers were", before, after, noList) {
		return
	}

	name := func(one *server.Container) string { return one.FullName() }

	compare(l, server.TopicContainers, tableOf(before, name), tableOf(after, name),
		texts{"new container %s", "container %s is gone"},
		func(name string, before, after []*server.Container) { l.container(name, before[0], after[0]) })
}

func (l *list) container(name string, before, after *server.Container) {
	if before.State != after.State {
		l.addf(server.TopicContainers, "%s is %s instead of %s", name, after.State, before.State)
	}

	if before.Image != after.Image {
		l.addf(server.TopicContainers, "%s runs %s instead of %s", name, after.Image, before.Image)
	} else if before.Built != nil && after.Built != nil && !before.Built.Equal(*after.Built) {
		l.addf(server.TopicContainers, "%s has another build of %s", name, after.Image)
	}
}

// open is a port with all addresses on which it listens.
type open struct {
	addresses []string
	port      *server.Port
}

func (l *list) ports() {
	before, after := l.before.Ports, l.after.Ports
	if !known(l, server.TopicPorts, "ports were", before, after, noList) {
		return
	}

	old, now := listening(before), listening(after)

	for _, name := range now.names {
		if one, known := now.named[name], old.named[name]; known != nil {
			l.port(name, known, one)
		} else if !one.isRandom() {
			l.addf(server.TopicPorts, "%s was opened%s", name, one.local())
		}
	}

	for _, name := range old.names {
		if now.named[name] == nil && !old.named[name].isRandom() {
			l.addf(server.TopicPorts, "%s was closed", name)
		}
	}
}

func (l *list) port(name string, before, after *open) {
	if before.isRandom() && after.isRandom() {
		return
	}

	if !slices.Equal(before.addresses, after.addresses) {
		l.addf(server.TopicPorts, "%s listens on %s instead of %s",
			name, strings.Join(after.addresses, ", "), strings.Join(before.addresses, ", "))
	}

	if old, now := before.port.Program, after.port.Program; old != "" && now != "" && old != now {
		l.addf(server.TopicPorts, "%s is %s instead of %s", name, now, old)
	}
}

// openList holds the ports by their name, in the order of the list.
type openList struct {
	names []string
	named map[string]*open
}

func listening(all []server.Port) openList {
	found := openList{named: make(map[string]*open, len(all))}

	for i := range all {
		name := fmt.Sprintf("%d/%s", all[i].Port, all[i].Protocol)
		if found.named[name] == nil {
			found.names = append(found.names, name)
			found.named[name] = &open{port: &all[i]}
		}

		found.named[name].addresses = append(found.named[name].addresses, all[i].Addresses...)
	}

	for _, one := range found.named {
		slices.Sort(one.addresses)
	}

	return found
}

func (o *open) local() string {
	if o.port.Open {
		return ""
	}

	return ", for the server itself"
}

// isRandom reports whether the system may have chosen the port. A program that asks for any free one gets another one
// after each start.
func (o *open) isRandom() bool {
	const firstRandom = 32768

	return !o.port.Open && o.port.Port >= firstRandom
}

func (l *list) ssh(before, after *server.SSH) {
	if !known(l, server.TopicUsers, "settings of SSH were", before, after, nothing) {
		return
	}

	if before.Passwords != after.Passwords {
		l.addf(server.TopicUsers, "passwords are now %s over SSH", allowed(after.Passwords))
	}

	if before.Root != after.Root {
		l.addf(server.TopicUsers, "the login of root over SSH is now %s instead of %s", after.Root, before.Root)
	}

	if !slices.Equal(before.Limits, after.Limits) {
		l.addf(server.TopicUsers, "SSH now has %s instead of %s", limits(after.Limits), limits(before.Limits))
	}
}

func allowed(is bool) string {
	return map[bool]string{true: "allowed", false: "not allowed"}[is]
}

func limits(all []string) string {
	return cmp.Or(strings.Join(all, ", "), "no list of users")
}
