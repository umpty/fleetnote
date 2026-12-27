package probe

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// account is a line of /etc/passwd.
type account struct {
	name, id, group, home, shell string
}

func accounts(text string) []account {
	var found []account

	for _, line := range lines(text) {
		const name, id, group, home, shell, count = 0, 2, 3, 5, 6, 7

		// A line that starts with a sign asks for accounts from elsewhere.
		fields := strings.Split(line, ":")
		if len(fields) != count || fields[name] == "" || strings.ContainsRune("+-#", rune(line[0])) {
			continue
		}

		found = append(found, account{fields[name], fields[id], fields[group], fields[home], fields[shell]})
	}

	return found
}

var closedShell = regexp.MustCompile(`/(nologin|false|sync|shutdown|halt)$`)

// logsIn reports whether the shell of the account is one.
func (a *account) logsIn() bool {
	return !closedShell.MatchString(a.shell)
}

const usersTopic = "users"

func (r *reader) users() {
	section := r.answer.get(usersTopic)
	if section == nil || !r.whole(section.find("passwd"), usersTopic) {
		return
	}

	r.sources(section)

	groups := r.groups(section)
	rules := r.sudoers(section)
	keys := r.keys(section)

	found := []server.User{}
	all := accounts(section.find("passwd").text())

	for i := range all {
		one := &all[i]

		number, valid := number64(one.id)
		if !one.logsIn() || !valid {
			continue
		}

		if len(found) == mostRows {
			r.unread("some users", "there are too many")

			break
		}

		user := server.User{Name: one.name, ID: number, Shell: safe.Line(cmp.Or(one.shell, "/bin/sh")), Keys: keys[one.name]}
		user.Admin, user.Rules = rules.admin(one, groups.of(one), r)
		found = append(found, user)
	}

	r.passwords(section, found)
	elsewhere := r.sshd(section, found)

	for i := range found {
		found[i].Name = safe.Line(found[i].Name)

		// Without a key in the usual place there can still be one elsewhere.
		if elsewhere && len(found[i].Keys) == 0 {
			found[i].Keys = nil
		}
	}

	r.server.Users = found
}

// sources names the places outside the files of the server that it takes accounts from, such as a directory. Asking
// them can start a service, and the files say nothing about them.
func (r *reader) sources(section *section) {
	local := []string{"files", "compat", "systemd", "altfiles", "db", "extrausers"}
	if section.find("no sssd") != nil {
		local = append(local, "sss")
	}

	settings := section.find("nsswitch")

	if settings.is(codeAbsent) {
		return
	}

	if !r.whole(settings, "users from other places than the files") {
		return
	}

	topics := map[string]string{"passwd": usersTopic, "group": "groups", "sudoers": "rules for sudo"}

	for _, line := range lines(settings.text()) {
		name, places, _ := strings.Cut(line, ":")
		places, _, _ = strings.Cut(places, "#")

		what := topics[strings.TrimSpace(name)]
		if what == "" {
			continue
		}

		for place := range strings.FieldsSeq(places) {
			if place[0] != '[' && !strings.HasSuffix(place, "]") && !slices.Contains(local, place) {
				r.unread(what+" from "+safe.Line(place), "only the files of the server are read")
			}
		}
	}
}

// groupList holds the names of the groups by their number, and the groups that name a user as a member.
type groupList struct {
	names   map[string]string
	members map[string][]string
}

func (r *reader) groups(section *section) groupList {
	list := groupList{names: map[string]string{}, members: map[string][]string{}}

	file := section.find("group")
	if !r.whole(file, "groups") {
		return list
	}

	for _, line := range lines(file.text()) {
		const name, id, members, count = 0, 2, 3, 4

		fields := strings.Split(line, ":")
		if len(fields) != count {
			continue
		}

		list.names[fields[id]] = fields[name]

		for member := range strings.SplitSeq(fields[members], ",") {
			if member != "" {
				list.members[member] = append(list.members[member], fields[name])
			}
		}
	}

	return list
}

// of returns the names of the groups of an account, the main one first.
func (g groupList) of(one *account) []string {
	var found []string
	if name := g.names[one.group]; name != "" {
		found = append(found, name)
	}

	return append(found, g.members[one.name]...)
}

// keys reads the files with keys. A user whose file could not be read to its end has no list, and is named.
func (r *reader) keys(section *section) map[string][]server.Key {
	found := map[string][]server.Key{}
	closed := map[string]map[string]bool{}
	spoiled := map[string]bool{}

	for _, item := range section.items[1:] {
		name, isKeys := strings.CutPrefix(item.name, "keys ")
		if !isKeys {
			continue
		}

		if found[name] == nil {
			found[name] = []server.Key{}
		}

		if item.is(codeAbsent) {
			continue
		}

		if why := item.fault(); why != "" {
			if closed[why] == nil {
				closed[why] = map[string]bool{}
			}

			closed[why][safe.Line(name)] = true
			spoiled[name] = true

			continue
		}

		found[name] = append(found[name], r.authorized(item, name)...)
	}

	for name := range spoiled {
		found[name] = nil
	}

	for _, why := range slices.Sorted(maps.Keys(closed)) {
		r.unread("keys of "+some(slices.Sorted(maps.Keys(closed[why]))), why)
	}

	return found
}

// some names the first of many and counts the others.
func some(names []string) string {
	const shown = 5

	if len(names) <= shown {
		return strings.Join(names, ", ")
	}

	return strings.Join(names[:shown], ", ") + " and " + words.Count(len(names)-shown, "other")
}

func (r *reader) passwords(section *section, users []server.User) {
	if !r.server.Login.Root {
		r.unread("passwords and rules for sudo", needsRoot)

		return
	}

	list := section.find("passwords")
	if list == nil || !list.ended || strings.TrimSpace(list.body) == "" {
		r.unread("passwords", "/etc/shadow could not be read")

		return
	}

	states := map[string][]string{}

	for _, line := range lines(list.text()) {
		const count = 3
		if fields := strings.Split(line, ":"); len(fields) == count {
			states[fields[0]] = fields[1:]
		}
	}

	for i := range users {
		if state, known := states[users[i].Name]; known {
			users[i].Password = safe.Line(state[0])
			users[i].Expired = r.expired(state[1])
		}
	}
}

// expired reads the last field of a line of /etc/shadow, a number of days.
func (r *reader) expired(text string) bool {
	day, valid := number64(text)
	if !valid || r.server.Clock == nil {
		return false
	}

	const seconds = uint64(24 * time.Hour / time.Second)

	return !moment(min(day, lastMoment/seconds) * seconds).After(r.server.Clock.Here)
}

var keyKind = regexp.MustCompile(`^(sk-)?(ssh|ecdsa)-[\w@.-]+$`)

// authorized reads the keys in a file of authorized_keys. Options in front of a key are not shown: they can hold a command.
func (r *reader) authorized(file *item, name string) []server.Key {
	found := []server.Key{}

	for _, line := range r.rows(file, "some keys of "+safe.Line(name)) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}

		kind, rest := cutWord(line)
		options := ""

		if !keyKind.MatchString(kind) {
			options, rest = cutOptions(line)
			kind, rest = cutWord(rest)
		}

		body, comment := cutWord(rest)

		data, err := base64.StdEncoding.DecodeString(body)
		if err != nil || len(data) == 0 || !keyKind.MatchString(kind) {
			continue
		}

		if strings.Contains(options, "cert-authority") {
			kind = "authority " + kind
		}

		key := server.Key{
			Kind: safe.Line(kind), Fingerprint: fingerprint(data), Comment: safe.Line(comment), Limited: options != "",
		}
		if options != "" {
			key.Digest = r.digest(options)
		}

		found = append(found, key)
	}

	return found
}

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)

	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// cutOptions cuts at the first space outside quotes, as sshd does.
func cutOptions(line string) (options, rest string) {
	quoted := false

	for at := 0; at < len(line); at++ {
		switch {
		case line[at] == '\\' && at+1 < len(line) && line[at+1] == '"':
			at++
		case line[at] == '"':
			quoted = !quoted
		case !quoted && (line[at] == ' ' || line[at] == '\t'):
			return line[:at], strings.TrimLeft(line[at:], " \t")
		}
	}

	return line, ""
}
