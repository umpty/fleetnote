package probe

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

func (r *reader) users() {
	section := r.answer.get("users")
	if section == nil {
		return
	}

	found, groups := accounts(section.main())
	keys := map[string][]server.Key{}

	for _, item := range section.items[1:] {
		if name, isKeys := strings.CutPrefix(item.name, "keys "); isKeys {
			keys[name] = append(keys[name], authorized(item.body)...)
		}
	}

	hidden := map[string]bool{}
	for _, note := range section.notes {
		hidden[note.code] = true
	}

	names := make([]string, 0, len(hidden))

	for i := range found {
		user := &found[i]
		user.Admin = admin(section, user, groups[user.Name])

		if hidden[user.Name] {
			names = append(names, safe.Line(user.Name))
		} else {
			user.Keys = append([]server.Key{}, keys[user.Name]...)
		}
	}

	r.unreadKeys(names)
	r.passwords(section, found)
	r.server.SSH = r.settings(section)

	for i := range found {
		found[i].Name = safe.Line(found[i].Name)
	}

	r.server.Users = found
}

// accounts reads the lines of the accounts, and returns the main group of each beside them.
func accounts(text string) (users []server.User, groups map[string]string) {
	users = []server.User{}
	groups = map[string]string{}

	for _, line := range lines(text) {
		const name, id, group, shell, count = 0, 1, 2, 4, 5

		fields := strings.Split(line, ":")
		if len(fields) != count {
			continue
		}

		if number, valid := number(fields[id]); valid {
			groups[fields[name]] = fields[group]
			users = append(users, server.User{Name: fields[name], ID: number, Shell: safe.Line(fields[shell])})
		}
	}

	return users, groups
}

func (r *reader) unreadKeys(names []string) {
	const shown = 5

	if len(names) == 0 {
		return
	}

	text := strings.Join(names[:min(len(names), shown)], ", ")
	if len(names) > shown {
		text += " and others"
	}

	r.unread("keys of "+text, needsRoot)
}

// admin returns what makes a user an administrator.
func admin(section *section, user *server.User, group string) string {
	if user.ID == 0 {
		return "root"
	}

	for _, line := range lines(section.item("groups")) {
		const name, id, members, count = 0, 1, 2, 3

		fields := strings.Split(line, ":")
		if len(fields) == count && (fields[id] == group || slices.Contains(strings.Split(fields[members], ","), user.Name)) {
			return "group " + safe.Line(fields[name])
		}
	}

	if slices.Contains(lines(section.item("sudoers")), user.Name) {
		return "sudo"
	}

	return ""
}

func (r *reader) passwords(section *section, users []server.User) {
	states := map[string][]string{}

	for _, line := range lines(section.item("passwords")) {
		const count = 3
		if fields := strings.Split(line, ":"); len(fields) == count {
			states[fields[0]] = fields[1:]
		}
	}

	if len(states) == 0 {
		r.unread("passwords and rules for sudo", r.closedOrMissing("there is no /etc/shadow"))

		return
	}

	for i := range users {
		state, known := states[users[i].Name]
		if !known {
			continue
		}

		users[i].Password = safe.Line(state[0])

		if day, valid := number(state[1]); valid && r.server.Clock != nil {
			const seconds = uint64(24 * time.Hour / time.Second)

			users[i].Expired = !moment(min(day, lastMoment/seconds) * seconds).After(r.server.Clock.Here)
		}
	}
}

// closedOrMissing returns the reason why something is not there, which for root is not a lack of rights.
func (r *reader) closedOrMissing(reason string) string {
	if r.server.Login.Root {
		return reason
	}

	return needsRoot
}

func (r *reader) settings(section *section) *server.SSH {
	values := map[string]string{}

	for _, line := range lines(section.item("sshd")) {
		name, value, _ := strings.Cut(line, " ")
		values[name] = value
	}

	if values["permitrootlogin"] == "" {
		r.unread("settings of the SSH server", r.closedOrMissing("sshd gave no answer"))

		return nil
	}

	r.otherKeys(values["authorizedkeysfile"], values["authorizedkeyscommand"])

	const yes = "yes"

	return &server.SSH{
		Passwords: values["passwordauthentication"] == yes || values["kbdinteractiveauthentication"] == yes,
		Root:      safe.Line(values["permitrootlogin"]),
	}
}

// otherKeys names the places for keys that the script does not look in.
func (r *reader) otherKeys(files, command string) {
	const why = "only .ssh in the home of each user is looked at"

	for _, file := range strings.Fields(files) {
		file = strings.TrimPrefix(file, "%h/")
		if file != "none" && file != ".ssh/authorized_keys" && file != ".ssh/authorized_keys2" {
			r.unread("keys in "+safe.Line(file), why)
		}
	}

	if command != "" && command != "none" {
		r.unread("keys from "+safe.Line(cutProgram(command)), why)
	}
}

// cutProgram drops the arguments of a command.
func cutProgram(command string) string {
	program, _ := cutWord(command)

	return program
}

// authorized reads the keys in a file of authorized_keys. Options in front of a key are not shown: they can hold a command.
func authorized(text string) []server.Key {
	var found []server.Key

	kinds := regexp.MustCompile(`^(sk-)?(ssh|ecdsa)-[\w@.-]+$`)

	for _, line := range lines(text) {
		kind, rest := cutWord(strings.TrimSpace(line))
		authority := false

		if !kinds.MatchString(kind) {
			var options string

			options, rest = cutOptions(strings.TrimSpace(line))
			kind, rest = cutWord(rest)
			authority = strings.Contains(options, "cert-authority")
		}

		body, comment := cutWord(rest)

		data, err := base64.StdEncoding.DecodeString(body)
		if err != nil || len(data) == 0 || !kinds.MatchString(kind) {
			continue
		}

		if authority {
			kind = "authority " + kind
		}

		sum := sha256.Sum256(data)
		found = append(found, server.Key{
			Kind:        safe.Line(kind),
			Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]),
			Comment:     safe.Line(comment),
		})
	}

	return found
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
