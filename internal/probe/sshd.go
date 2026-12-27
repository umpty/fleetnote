package probe

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	sshdTopic = "settings of the SSH server"
	yes       = "yes"
)

// logins is what comes together while each user is judged.
type logins struct {
	// signers are the files with keys that sign certificates.
	signers map[string]bool
	// doubts are the names of users by the reason why something about them is not known.
	doubts map[string][]string
	// spaced are paths of keys that have a space in them, which the answer of sshd does not mark.
	spaced []string
	split  []string
	// refusesEmpty says that PAM takes no empty password.
	refusesEmpty bool
}

func (l *logins) doubt(why, name string) {
	l.doubts[why] = append(l.doubts[why], safe.Line(name))
}

// sshd reads what the SSH server itself says about its settings, in general and for each user.
func (r *reader) sshd(section *section, people []person, users []server.User) {
	r.sshdInGeneral(section.find("sshd"))
	r.settingsForSome(section)
	r.otherLogins(section)

	seen := &logins{signers: map[string]bool{}, doubts: map[string][]string{}, spaced: spacedKeys(section)}
	if pam := section.find("pam"); pam != nil {
		seen.refusesEmpty = !slices.Contains(lines(pam.text()), "nullok")
		r.modules(options(section.find("sshd").text()), pam)
	}

	for i := range users {
		r.sshdFor(section, seen, &people[i], &users[i])
	}

	if len(seen.split) > 0 {
		r.unread("keys of "+some(seen.split), "the path of their file has a space")
	}

	for _, why := range slices.Sorted(maps.Keys(seen.doubts)) {
		if program, isKeys := strings.CutPrefix(why, keysFrom); isKeys {
			r.unread("keys of "+some(seen.doubts[why])+" from "+program, "the program is not asked")
		} else {
			r.unread("how SSH lets in "+some(seen.doubts[why]), why)
		}
	}
}

// modules names what PAM asks for besides a password.
func (r *reader) modules(general sshSettings, pam *item) {
	if !general.is("usepam") {
		return
	}

	for _, line := range lines(pam.text()) {
		if name, found := strings.CutPrefix(line, "module "); found {
			r.unread("what "+safe.Line(name)+" asks of a login over SSH", "only the settings of the SSH server are judged")
		}
	}
}

func (r *reader) sshdInGeneral(general *item) {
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
}

func (r *reader) sshdFor(section *section, seen *logins, one *person, user *server.User) {
	answer := section.find("sshd " + one.name)
	if r.server.SSH == nil || answer.fault() != "" || answer.text() == "" {
		r.sshdSilent(seen, one, user)

		return
	}

	values := options(answer.text())
	r.otherKeys(values, seen, user, one.name)

	found := access{}
	if values.is("usepam") || !barred(section, one.name) {
		found = values.access(one, user)
	}

	if user.Password == server.PasswordNone && values.is("usepam") && seen.refusesEmpty {
		found.password = false
	}

	if found.why != "" {
		seen.doubt(found.why, one.name)
	} else {
		user.SSHPassword, user.SSHKey = new(found.password), new(found.key)
	}
}

const keysFrom = "keys from "

// Words that several lists of the script have.
const (
	wordFile = "file"
	wordUser = "user"
)

func (r *reader) sshdSilent(seen *logins, one *person, user *server.User) {
	// Without a key in the usual place there can still be one elsewhere.
	if len(user.Keys) == 0 {
		user.Keys = nil
	}

	if r.server.SSH != nil {
		seen.doubt("sshd did not tell", one.name)
	}
}

var (
	keysFile   = regexp.MustCompile(`(?i)^\s*authorizedkeysfile[\s=]+(.*)$`)
	quotedWord = regexp.MustCompile(`(?:[^\s"'\\]|\\.|"[^"]*"|'[^']*')+`)
)

// spacedKeys returns the paths of files with keys that have a space in them. sshd names them without the quotes, so
// that nobody can tell from its answer where one path ends.
func spacedKeys(section *section) []string {
	var found []string

	for _, item := range section.items[1:] {
		if !strings.HasPrefix(item.name, "sshd settings ") {
			continue
		}

		for _, line := range lines(item.text()) {
			setting := keysFile.FindStringSubmatch(line)
			if setting == nil {
				continue
			}

			for _, word := range quotedWord.FindAllString(setting[1], -1) {
				if file := strings.NewReplacer(`"`, "", "'", "", `\ `, " ").Replace(word); strings.ContainsAny(file, " \t") {
					found = append(found, file)
				}
			}
		}
	}

	return found
}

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

func (s sshSettings) access(one *person, user *server.User) access {
	let := s.lets(one)
	if let == unclear {
		return access{why: "it depends on where the login comes from"}
	}

	if let == no || s.shut(user) {
		return access{}
	}

	return s.methods(access{password: s.passwords() && s.takesPassword(user), key: s.is("pubkeyauthentication")})
}

// shut reports whether nothing lets in the user.
func (s sshSettings) shut(user *server.User) bool {
	return user.Expired || user.ID == 0 && s.first("permitrootlogin") == no.String()
}

// takesPassword reports whether the password of this user would do.
func (s sshSettings) takesPassword(user *server.User) bool {
	if user.ID == 0 && s.first("permitrootlogin") != yes {
		return false
	}

	if user.Password != server.PasswordNone {
		return true
	}

	// An empty password lets in without any method, and where methods are named sshd hangs up on that.
	methods := s.first("authenticationmethods")

	return s.is("permitemptypasswords") && (methods == "" || methods == anyMethod)
}

func (a answer3) String() string {
	return map[answer3]string{no: "no", certainly: yes, unclear: "not known"}[a]
}

const anyMethod = "any"

// methods takes away what is not enough by itself.
func (s sshSettings) methods(found access) access {
	alone, together := s.kinds()

	switch {
	case len(alone) == 0 && !together || alone[anyMethod]:
		return found
	case together:
		return access{why: "it asks for more than one thing"}
	}

	password := alone["password"] && s.is("passwordauthentication") || alone["dialog"] && s.dialog()

	return access{password: found.password && password, key: found.key && alone["key"]}
}

// kinds returns the methods that are enough by themselves, and whether there are some that go only with others.
func (s sshSettings) kinds() (alone map[string]bool, together bool) {
	alone = map[string]bool{}
	names := map[string]string{anyMethod: anyMethod, "publickey": "key", "password": "password", "keyboard-interactive": "dialog"}

	for chain := range strings.FieldsSeq(strings.Join(s["authenticationmethods"], " ")) {
		kinds := map[string]bool{}

		for method := range strings.SplitSeq(chain, ",") {
			method, _, _ = strings.Cut(method, ":")
			kinds[names[method]] = true
		}

		if len(kinds) > 1 {
			together = true
		} else {
			maps.Copy(alone, kinds)
		}
	}

	return alone, together
}

// lets reports whether the lists of users and groups let somebody in, in the order of sshd.
func (s sshSettings) lets(one *person) answer3 {
	switch denied, let := s.listed("denyusers", one), s.listed("allowusers", one); {
	case denied == certainly || len(s["allowusers"]) > 0 && let == no || s.shutsGroup(one):
		return no
	case denied == unclear || let == unclear:
		return unclear
	default:
		return certainly
	}
}

func (s sshSettings) shutsGroup(one *person) bool {
	return s.grouped("denygroups", one) || len(s["allowgroups"]) > 0 && !s.grouped("allowgroups", one)
}

// listed reports whether a user stands on a list, where a name can have the place behind it that the login comes from.
func (s sshSettings) listed(list string, one *person) answer3 {
	found := no

	// Each name stands on a line of its own, also one with a space in it.
	for _, pattern := range s[list] {
		name, place, _ := strings.Cut(pattern, "@")

		switch fits, err := path.Match(name, one.name); {
		case err != nil || fits && place != "" && place != "*":
			found = unclear
		case fits && found == no:
			found = certainly
		}
	}

	return found
}

func (s sshSettings) grouped(list string, one *person) bool {
	for _, pattern := range s[list] {
		if slices.ContainsFunc(one.groups, func(name string) bool {
			fits, err := path.Match(pattern, name)

			return err == nil && fits
		}) {
			return true
		}
	}

	return false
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
		case wordUser, "group":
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
		case wordFile:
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
func (r *reader) otherKeys(values sshSettings, seen *logins, user *server.User, name string) {
	if slices.ContainsFunc(seen.spaced, func(file string) bool { return strings.Contains(values.first("authorizedkeysfile"), file) }) {
		user.Keys = nil
		seen.split = append(seen.split, safe.Line(name))
	}

	if program, _ := cutWord(values.first("authorizedkeyscommand")); program != "" && program != none {
		seen.doubt(keysFrom+safe.Line(program), name)

		if len(user.Keys) == 0 {
			user.Keys = nil
		}
	}

	if signers := values.first("trustedusercakeys"); signers != "" && signers != none && !seen.signers[signers] {
		seen.signers[signers] = true
		r.unread("logins with certificates that "+safe.Line(signers)+" signs", "who has one is not known here")
	}
}
