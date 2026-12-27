package change

import (
	"strings"

	"github.com/umpty/fleetnote/internal/server"
)

func (l *list) users() {
	before, after := l.before.Users, l.after.Users
	if !known(l, server.TopicUsers, "users were", before, after, noList) {
		return
	}

	name := func(one *server.User) string { return one.Name }
	old := tableOf(before, name)

	compare(l, server.TopicUsers, old, tableOf(after, name), texts{"%s may log in", "%s may no longer log in"},
		func(_ string, before, after []*server.User) { l.user(before[0], after[0]) })

	for i := range after {
		if one := &after[i]; old.named[one.Name] == nil && one.Admin != "" {
			l.addf(server.TopicUsers, "%s", power(one))
		}
	}
}

// power tells what the user may do as an administrator.
func power(one *server.User) string {
	if strings.HasPrefix(one.Admin, "sudo ") {
		return one.Name + " may use " + one.Admin
	}

	return one.Name + " is an administrator by " + one.Admin
}

func (l *list) user(before, after *server.User) {
	l.rights(before, after)

	if before.Password != "" && after.Password != "" && before.Password != after.Password {
		l.addf(server.TopicUsers, "the password of %s is %s instead of %s", after.Name, after.Password, before.Password)
	}

	if before.Expired != after.Expired {
		l.addf(server.TopicUsers, "the account of %s is %s", after.Name, map[bool]string{true: "expired", false: "no longer expired"}[after.Expired])
	}

	l.ways(before, after)
	l.keys(before, after)
}

// rights compares what makes a user an administrator. Without a digest the rules for sudo were not read.
func (l *list) rights(before, after *server.User) {
	unread := before.Rules == ""
	if after.Rules == "" && !unread {
		return
	}

	switch {
	case before.Admin == after.Admin:
		if before.Rules != after.Rules && !unread {
			l.addf(server.TopicUsers, "%s has other rules for sudo", after.Name)
		}
	case unread && after.Rules != "":
		l.addf(server.TopicUsers, "%s, or it was not read the last time", power(after))
	case after.Admin == "":
		l.addf(server.TopicUsers, "%s is no longer an administrator", after.Name)
	default:
		l.addf(server.TopicUsers, "%s", power(after))
	}
}

// ways tell what changed for one user, and nothing about passwords when it changed for all of them.
func (l *list) ways(before, after *server.User) {
	general := l.before.SSH
	all := general != nil && l.after.SSH != nil && general.Passwords != l.after.SSH.Passwords

	for _, way := range []struct {
		name     string
		old, now *bool
		quiet    bool
	}{
		{"a password", before.SSHPassword, after.SSHPassword, all},
		{"a key", before.SSHKey, after.SSHKey, false},
	} {
		if way.old != nil && way.now != nil && *way.old != *way.now && !way.quiet {
			l.addf(server.TopicUsers, "%s over SSH is now %s for %s", way.name, allowed(*way.now), after.Name)
		}
	}
}

func (l *list) keys(before, after *server.User) {
	if !known(l, server.TopicUsers, "the keys of "+after.Name+" were", before.Keys, after.Keys, noList) {
		return
	}

	name := func(one *server.Key) string { return strings.TrimSpace(one.Fingerprint + " " + one.Comment) }

	compare(l, server.TopicUsers, tableOf(before.Keys, name), tableOf(after.Keys, name),
		texts{after.Name + " has a new key %s", after.Name + " lost the key %s"},
		func(name string, old, now []*server.Key) { l.limits("the key "+name+" of "+after.Name, old, now) })
}

// limits compares what stands in front of a key. The same key can be there more than once.
func (l *list) limits(name string, before, after []*server.Key) {
	value := func(one *server.Key) string { return "=" + one.Digest }

	switch old, now := unlimited(before), unlimited(after); {
	case old == 0 && now > 0:
		l.addf(server.TopicUsers, "%s has no limits anymore", name)
	case old > 0 && now == 0:
		l.addf(server.TopicUsers, "%s has limits now", name)
	case len(before) == len(after) && differs(before, after, value):
		l.addf(server.TopicUsers, "%s has other limits", name)
	}
}

func unlimited(all []*server.Key) int {
	count := 0

	for _, one := range all {
		if !one.Limited {
			count++
		}
	}

	return count
}
