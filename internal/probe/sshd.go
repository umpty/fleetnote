package probe

import (
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	sshdTopic = "settings of the SSH server"
	yes       = "yes"
)

// sshd reads what the SSH server itself says about its settings, in general and for each user when they differ. It
// returns whether there can be keys in other places than the usual one.
func (r *reader) sshd(section *section, users []server.User) (elsewhere bool) {
	general := section.find("sshd")

	switch {
	case !r.server.Login.Root:
		r.unread(sshdTopic, needsRoot)

		return true
	case general == nil:
		r.unread(sshdTopic, "there is no sshd to ask")

		return true
	case general.fault() != "" || general.text() == "":
		r.unread(sshdTopic, "sshd gave no answer")

		return true
	}

	values := options(general.text())
	r.server.SSH = &server.SSH{Passwords: passwords(values), Root: safe.Line(values["permitrootlogin"][0]), Limits: limits(values)}

	elsewhere = r.otherKeys(values["authorizedkeysfile"], values["authorizedkeyscommand"])
	r.addresses(section)

	var closed []string

	for i := range users {
		answer := section.find("sshd " + users[i].Name)
		if answer.fault() != "" || answer.text() == "" {
			closed = append(closed, safe.Line(users[i].Name))
		} else {
			users[i].SSHPassword = new(mayUsePassword(options(answer.text()), &users[i]))
		}
	}

	if len(closed) > 0 {
		r.unread("whether a password is enough for "+some(closed), "sshd did not tell")
	}

	return elsewhere
}

func options(text string) map[string][]string {
	values := map[string][]string{"permitrootlogin": {""}, "authorizedkeyscommand": {"none"}}

	for _, line := range lines(text) {
		name, value, _ := strings.Cut(line, " ")

		name = strings.ToLower(name)
		if name == "permitrootlogin" || name == "authorizedkeyscommand" {
			values[name] = []string{value}
		} else {
			values[name] = append(values[name], value)
		}
	}

	return values
}

func passwords(values map[string][]string) bool {
	for _, name := range []string{"passwordauthentication", "kbdinteractiveauthentication", "challengeresponseauthentication"} {
		for _, value := range values[name] {
			if value == yes {
				return true
			}
		}
	}

	return false
}

func mayUsePassword(values map[string][]string, user *server.User) bool {
	return passwords(values) && (user.ID != 0 || values["permitrootlogin"][0] == yes)
}

func limits(values map[string][]string) []string {
	found := []string{}

	for _, name := range []string{"allowusers", "denyusers", "allowgroups", "denygroups"} {
		for _, value := range values[name] {
			found = append(found, name+" "+safe.Line(value))
		}
	}

	return found
}

// addresses names the settings that depend on where somebody comes from. They are asked for an address outside.
func (r *reader) addresses(section *section) {
	for _, item := range section.items[1:] {
		if item.name != "sshd settings" || !r.whole(item, sshdTopic) {
			continue
		}

		for _, line := range lines(item.text()) {
			words := strings.Fields(strings.ToLower(line))
			if len(words) == 0 || words[0] != "match" {
				continue
			}

			if slices.ContainsFunc(words, func(word string) bool {
				return slices.Contains([]string{"address", "host", "localaddress", "localport", "rdomain"}, word)
			}) {
				r.unread("settings of the SSH server for some addresses", "they are read as for an address outside")

				return
			}
		}
	}
}

// otherKeys names the places for keys that the script does not look in, and returns whether there are any.
func (r *reader) otherKeys(files, commands []string) bool {
	const why = "only .ssh in the home of each user is looked at"

	elsewhere := false

	for _, list := range files {
		for file := range strings.FieldsSeq(list) {
			file = strings.TrimPrefix(file, "%h/")
			if file != none && file != ".ssh/authorized_keys" && file != ".ssh/authorized_keys2" {
				r.unread("keys in "+safe.Line(file), why)

				elsewhere = true
			}
		}
	}

	for _, command := range commands {
		if program, _ := cutWord(command); program != "" && program != none {
			r.unread("keys from "+safe.Line(program), why)

			elsewhere = true
		}
	}

	return elsewhere
}
