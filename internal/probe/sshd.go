package probe

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	sshdTopic = "settings of the SSH server"
	yes       = "yes"
)

// sshd reads what the SSH server itself says about its settings, in general and for each user.
func (r *reader) sshd(section *section, people []person, users []server.User) {
	general := section.find("sshd")

	switch {
	case !r.server.Login.Root:
		r.unread(sshdTopic, needsRoot)
	case general == nil:
		r.unread(sshdTopic, "there is no sshd to ask")
	case general.fault() != "" || general.text() == "":
		r.unread(sshdTopic, "sshd gave no answer")
	default:
		values := options(general.text())
		r.server.SSH = &server.SSH{Passwords: values.passwords(), Root: safe.Line(values.first("permitrootlogin")), Limits: values.limits()}
	}

	r.settingsForSome(section)
	r.otherLogins(section)

	answers := map[string]string{}
	doubts := map[string][]string{}
	doubt := func(what, name string) { doubts[what] = append(doubts[what], safe.Line(name)) }

	for i := range users {
		name := people[i].name

		answer := section.find("sshd " + name)
		if r.server.SSH == nil || answer.fault() != "" || answer.text() == "" {
			// Without a key in the usual place there can still be one elsewhere.
			if len(users[i].Keys) == 0 {
				users[i].Keys = nil
			}

			if r.server.SSH != nil {
				doubt("sshd did not tell", name)
			}

			continue
		}

		values := options(answer.text())
		r.otherKeys(values, answers, doubt, &users[i], name)

		access := values.access(&people[i], &users[i], barred(section, name))
		if access.why != "" {
			doubt(access.why, name)
		} else {
			users[i].SSHPassword, users[i].SSHKey = new(access.password), new(access.key)
		}
	}

	for _, why := range slices.Sorted(maps.Keys(doubts)) {
		if program, isKeys := strings.CutPrefix(why, keysFrom); isKeys {
			r.unread("keys of "+some(doubts[why])+" from "+program, "the program is not asked")
		} else {
			r.unread("how SSH lets in "+some(doubts[why]), why)
		}
	}
}

const keysFrom = "keys from "

// barred reports whether the password has the mark that also keeps out keys when PAM is not used.
func barred(section *section, name string) bool {
	for _, line := range lines(section.find("passwords").text()) {
		if state, found := strings.CutPrefix(line, name+":"); found {
			return strings.HasPrefix(state, "barred:")
		}
	}

	return false
}

// settings are those of sshd by their name in small letters.
type sshSettings map[string][]string

func options(text string) sshSettings {
	values := sshSettings{}

	for _, line := range lines(text) {
		name, value, _ := strings.Cut(line, " ")
		name = strings.ToLower(name)
		values[name] = append(values[name], value)
	}

	return values
}

func (s sshSettings) first(name string) string {
	if len(s[name]) == 0 {
		return ""
	}

	return s[name][0]
}

func (s sshSettings) is(name string) bool {
	return strings.EqualFold(s.first(name), yes)
}

// passwords reports whether a password is one of the ways. The dialog that another setting names asks for one only
// through PAM.
func (s sshSettings) passwords() bool {
	return s.is("passwordauthentication") || s.dialog()
}

func (s sshSettings) dialog() bool {
	return s.is("usepam") && (s.is("kbdinteractiveauthentication") || s.is("challengeresponseauthentication"))
}

func (s sshSettings) limits() []string {
	found := []string{}

	for _, name := range []string{"allowusers", "denyusers", "allowgroups", "denygroups"} {
		for _, value := range s[name] {
			found = append(found, name+" "+safe.Line(value))
		}
	}

	return found
}

// access tells how a user gets in. A reason stands there when it cannot be told.
type access struct {
	password, key bool
	why           string
}

func (s sshSettings) access(one *person, user *server.User, barred bool) access {
	let := s.lets(one)
	if let == unclear {
		return access{why: "it depends on where the login comes from"}
	}

	root := s.first("permitrootlogin")
	found := access{password: s.passwords(), key: s.is("pubkeyauthentication")}

	switch {
	case let == no || user.Expired || user.ID == 0 && root == no.String():
		return access{}
	case barred && !s.is("usepam"):
		return access{}
	}

	if user.Password == server.PasswordNone {
		// An empty password lets in without any method, and where methods are named sshd hangs up on that.
		methods := s.first("authenticationmethods")
		found.password = found.password && s.is("permitemptypasswords") && (methods == "" || methods == "any")
	}

	found.password = found.password && (user.ID != 0 || root == yes)

	return s.methods(found)
}

func (a answer3) String() string {
	return map[answer3]string{no: "no", certainly: yes, unclear: "not known"}[a]
}

// methods takes away what is not enough by itself.
func (s sshSettings) methods(found access) access {
	alone := map[string]bool{}
	more := false

	for _, chain := range strings.Fields(strings.Join(s["authenticationmethods"], " ")) {
		kinds := map[string]bool{}

		for method := range strings.SplitSeq(chain, ",") {
			method, _, _ = strings.Cut(method, ":")
			kinds[map[string]string{"any": "any", "publickey": "key", "password": "password", "keyboard-interactive": "dialog"}[method]] = true
		}

		if len(kinds) > 1 {
			more = true

			continue
		}

		maps.Copy(alone, kinds)
	}

	if len(alone) == 0 && !more || alone["any"] {
		return found
	}

	if more {
		return access{why: "it asks for more than one thing"}
	}

	password := alone["password"] && s.is("passwordauthentication") || alone["dialog"] && s.dialog()

	return access{password: found.password && password, key: found.key && alone["key"]}
}

// lets reports whether the lists of users and groups let somebody in, in the order of sshd.
func (s sshSettings) lets(one *person) answer3 {
	listed := func(list string) answer3 {
		found := no

		for _, value := range s[list] {
			for pattern := range strings.FieldsSeq(value) {
				name, place, hasPlace := strings.Cut(pattern, "@")

				switch fits, err := path.Match(name, one.name); {
				case err != nil:
					found = max(found, unclear)
				case fits && hasPlace && place != "*":
					found = unclear
				case fits && found == no:
					found = certainly
				}
			}
		}

		return found
	}

	grouped := func(list string) bool {
		return slices.ContainsFunc(s[list], func(value string) bool {
			return slices.ContainsFunc(strings.Fields(value), func(pattern string) bool {
				return slices.ContainsFunc(one.groups, func(name string) bool {
					fits, err := path.Match(pattern, name)

					return err == nil && fits
				})
			})
		})
	}

	switch denied, let := listed("denyusers"), listed("allowusers"); {
	case denied == certainly || len(s["allowusers"]) > 0 && let == no || grouped("denygroups") || len(s["allowgroups"]) > 0 && !grouped("allowgroups"):
		return no
	case denied == unclear || let == unclear:
		return unclear
	default:
		return certainly
	}
}

// settingsForSome names the settings that depend on more than the user, and the files that could not be read.
func (r *reader) settingsForSome(section *section) {
	for _, item := range section.items[1:] {
		file, isSettings := strings.CutPrefix(item.name, "sshd settings ")
		if !isSettings || !r.whole(item, sshdTopic+" in "+safe.Line(file)) {
			continue
		}

		for _, line := range lines(item.text()) {
			line = strings.ReplaceAll(strings.ReplaceAll(line, "=", " "), `"`, "")

			words := strings.Fields(line)
			if len(words) == 0 || !strings.EqualFold(words[0], "match") {
				continue
			}

			if dependsOnMore(words[1:]) {
				r.unread("settings of the SSH server for "+safe.Line(strings.Join(words[1:], " ")), "they hold for some logins only, and one from outside is judged")
			}
		}
	}
}

// dependsOnMore reports whether the words behind Match ask for more than the user and the groups of a login.
func dependsOnMore(words []string) bool {
	for i := 0; i < len(words); i++ {
		switch strings.ToLower(words[i]) {
		case "all", "invalid-user":
		case "user", "group":
			i++
		default:
			return true
		}
	}

	return false
}

// otherLogins names the ways to log in that are not looked at.
func (r *reader) otherLogins(section *section) {
	for _, line := range lines(section.find("other logins").text()) {
		kind, name, _ := strings.Cut(line, " ")
		name = safe.Line(name)

		switch kind {
		case "program":
			r.unread("logins through "+name, "only the settings of OpenSSH are read")
		case "file":
			r.unread("settings of an SSH server in "+name, "only those of the usual one are read")
		case "option":
			r.unread("setting "+name+" of an SSH server", "it stands on its command line")
		}
	}

	general := section.find("sshd")
	if general.fault() != "" {
		return
	}

	values := options(general.text())
	if section.find("keytab") != nil && (values.is("gssapiauthentication") || values.is("kerberosauthentication")) {
		r.unread("logins with Kerberos", "who has an account there is not known here")
	}

	if values.is("hostbasedauthentication") {
		r.unread("logins from trusted servers", "they are not read")
	}
}

// otherKeys names the keys that the files of a user do not tell about.
func (r *reader) otherKeys(values sshSettings, answers map[string]string, doubt func(what, name string), user *server.User, name string) {
	if program, _ := cutWord(values.first("authorizedkeyscommand")); program != "" && program != none {
		doubt(keysFrom+safe.Line(program), name)

		if len(user.Keys) == 0 {
			user.Keys = nil
		}
	}

	if signers := values.first("trustedusercakeys"); signers != "" && signers != none && answers[signers] == "" {
		answers[signers] = name
		r.unread("logins with certificates that "+safe.Line(signers)+" signs", "who has one is not known here")
	}
}
