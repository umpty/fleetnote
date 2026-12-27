package probe

import (
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
)

const sudoTopic = "rules for sudo"

// ruleList is what cvtsudoers makes of the rules for sudo. It has read every file that is included.
type ruleList struct {
	known bool
	// docker are the groups that may use docker, by name or number.
	docker   []string
	specs    []spec
	defaults []defaults
	aliases  aliases
	host     host
	root     *person
	now      time.Time
}

type spec struct {
	Users    []member          `json:"User_List"`
	Hosts    []member          `json:"Host_List"`
	Commands []json.RawMessage `json:"Cmnd_Specs"`
}

// member is one of the ways to name a user, a group, a server or a command.
type member struct {
	User     *string `json:"username"`
	ID       *uint64 `json:"userid"`
	Group    string  `json:"usergroup"`
	GroupID  *uint64 `json:"usergid"`
	Host     string  `json:"hostname"`
	Address  string  `json:"networkaddr"`
	Command  string  `json:"command"`
	Negated  bool    `json:"negated"`
	Netgroup string  `json:"netgroup"`
	// These stand for a list of others.
	UserAlias    string `json:"useralias"`
	BecomeAlias  string `json:"runasalias"`
	HostAlias    string `json:"hostalias"`
	CommandAlias string `json:"cmndalias"`
	// With one of these a command counts only for a program with this content.
	Digest224 json.RawMessage `json:"sha224"`
	Digest256 json.RawMessage `json:"sha256"`
	Digest384 json.RawMessage `json:"sha384"`
	Digest512 json.RawMessage `json:"sha512"`
}

func (m *member) isDigest() bool {
	return m.Digest224 != nil || m.Digest256 != nil || m.Digest384 != nil || m.Digest512 != nil
}

// person is an account with all its groups.
type person struct {
	*account

	groups   []string
	groupIDs []string
	// groupNames are the names of these numbers, or the numbers themselves.
	groupNames []string
}

// answer3 is an answer that can be missing.
type answer3 int

const (
	no answer3 = iota
	certainly
	unclear
)

const everybody = "ALL"

// decide goes through a list from its end, as sudo does: the last member that fits decides.
func decide(list []member, fits func(*member) answer3) answer3 {
	for i := len(list) - 1; i >= 0; i-- {
		switch fits(&list[i]) {
		case unclear:
			return unclear
		case certainly:
			if list[i].Negated {
				return no
			}

			return certainly
		case no:
		}
	}

	return no
}

func answerOf(is bool) answer3 {
	return map[bool]answer3{true: certainly, false: no}[is]
}

func (p *person) is(one *member) answer3 {
	switch {
	case one.User != nil:
		return answerOf(*one.User == everybody || strings.EqualFold(*one.User, p.name))
	case one.ID != nil:
		return answerOf(isNumber(p.id, *one.ID))
	case one.Group != "":
		return answerOf(slices.ContainsFunc(p.groups, func(name string) bool { return strings.EqualFold(name, one.Group) }))
	case one.GroupID != nil:
		return answerOf(slices.ContainsFunc(p.groupIDs, func(id string) bool { return isNumber(id, *one.GroupID) }))
	default:
		return unclear
	}
}

func isNumber(text string, number uint64) bool {
	value, valid := number64(text)

	return valid && value == number
}

// sudoers reads the rules as root. Those of which nobody here can tell whether they hold are named with the users.
func (r *reader) sudoers(section *section, root *person) ruleList {
	if section.find("doas") != nil {
		r.unread("rules for doas", "they are not read")
	}

	given := section.find("sudoers")
	if !r.server.Login.Root || given == nil {
		return ruleList{known: r.server.Login.Root}
	}

	rules, readable := r.sudoFile(given)
	if !readable {
		return ruleList{}
	}

	become, readable := r.sudoFile(section.find("sudoers become"))
	if !readable {
		return ruleList{}
	}

	for i := range become.Defaults {
		become.Defaults[i].become = true
	}

	list := ruleList{
		known: true, specs: rules.Specs, aliases: rules.aliases, defaults: slices.Concat(rules.Defaults, become.Defaults), host: r.host(section), root: root,
	}
	list.resolve()

	if r.server.Clock != nil {
		list.now = r.server.Clock.Server
	}

	list.host.elsewhere = slices.ContainsFunc(list.defaults, func(one defaults) bool { return one.has("fqdn") })

	return list
}

type sudoFile struct {
	aliases

	Specs    []spec     `json:"User_Specs"`
	Defaults []defaults `json:"Defaults"`
}

func (r *reader) sudoFile(item *item) (file sudoFile, readable bool) {
	if !r.whole(item, sudoTopic) {
		return file, false
	}

	// It writes nothing at all when there is nothing of what it was asked for.
	if strings.TrimSpace(item.body) == "" {
		return file, true
	}

	if err := json.Unmarshal([]byte(item.body), &file); err != nil {
		r.unread(sudoTopic, noSenseReason)

		return file, false
	}

	return file, true
}

// grant is what the rules give one user on this server.
type grant struct {
	who   *person
	rules []string
	// allowed are the commands that no later rule took back. Everything says that every command is one of them, as root.
	allowed    []permit
	everything bool
	// free says that everything goes without a password.
	free bool
	// doubts are the reasons why it can be more or less than this.
	doubts []string
	ways   ways
}

// permit is a command and the users that it can run as.
type permit struct {
	command, as string
	// whom are the users that it can run as.
	whom []member
	// asRoot says that it can run as root, onlyRoot that it runs as nobody else, and grouped that it can run with another
	// group.
	asRoot, onlyRoot, grouped bool
	// free says that it asks for no password.
	free bool
}

// grant follows all rules in their order, because a later one can take back what an earlier one gave.
func (l *ruleList) grant(one *person) grant {
	given := grant{who: one, ways: l.ways(one)}

	for _, spec := range l.specs {
		user, here := decide(spec.Users, one.is), decide(spec.Hosts, l.host.is)

		switch {
		case user == no || here == no:
			continue
		case user == unclear:
			given.doubts = append(given.doubts, "a rule is for a netgroup or for a group from elsewhere")

			continue
		case here == unclear:
			given.doubts = append(given.doubts, "whether a rule holds on this server is not known")

			continue
		}

		for _, raw := range spec.Commands {
			l.follow(&given, raw)
		}
	}

	given.doubts = append(given.doubts, given.ways.doubts...)

	return given
}

// commands are some commands with what holds for them.
type commands struct {
	As       []member                     `json:"runasusers"`
	AsGroups []member                     `json:"runasgroups"`
	Options  []map[string]json.RawMessage `json:"Options"`
	What     []member                     `json:"Commands"`
}

func (l *ruleList) follow(given *grant, raw json.RawMessage) {
	var rule commands
	if json.Unmarshal(raw, &rule) != nil {
		given.doubts = append(given.doubts, "a rule makes no sense")

		return
	}

	if !rule.holds(l.now) {
		return
	}

	for _, part := range []*[]member{&rule.As, &rule.AsGroups, &rule.What} {
		*part = l.aliases.resolve(*part, deepest)
	}

	given.rules = append(given.rules, rule.text(raw))

	given.doubts = append(given.doubts, rule.strange()...)

	asRoot := l.asRoot(&rule, given.ways.become)
	if asRoot == unclear {
		given.doubts = append(given.doubts, "whether a rule is for root is not known")
	}

	as := rule.permit(given, asRoot == certainly)

	for i := range rule.What {
		as.command = rule.What[i].name()

		switch {
		case !rule.What[i].isKnown():
		case rule.What[i].Negated:
			given.take(&rule, as)
		case as.command != listing && !rule.givesNothing(given.who, given.ways.become):
			given.give(as)
		}
	}
}

// permit holds what all commands of a rule have in common.
func (c *commands) permit(given *grant, asRoot bool) permit {
	return permit{
		as: c.become(), whom: c.whom(given.ways.become), asRoot: asRoot, onlyRoot: c.onlyRoot(given.ways.become), grouped: len(c.AsGroups) > 0,
		free: given.ways.exempt || c.free(given.ways.free),
	}
}

// text is what tells a rule from another one. As it stands it has more than is read here, and the one that is read has
// what its names stand for.
func (c *commands) text(raw json.RawMessage) string {
	var plain bytes.Buffer

	text, err := json.Marshal(c)
	if json.Compact(&plain, raw) != nil || err != nil {
		return string(raw)
	}

	return plain.String() + string(text)
}

func (g *grant) give(one permit) {
	g.allowed = append(g.allowed, one)

	if one.command == everybody && one.asRoot {
		g.everything, g.free = true, one.free
	}
}

// take takes back the commands that a rule forbids.
func (g *grant) take(rule *commands, back permit) {
	all := back.command == everybody
	g.everything = g.everything && (!all || !back.asRoot)

	left := g.allowed[:0]

	for _, earlier := range g.allowed {
		if all || back.command == earlier.command {
			if rule.covers(&back, &earlier) {
				continue
			}

			// What is left of a command can still run as others.
			earlier.asRoot = earlier.asRoot && !back.asRoot
		}

		left = append(left, earlier)
	}

	g.allowed = left
}

// covers reports whether a rule that forbids a command leaves nothing of an earlier one that allowed it.
func (c *commands) covers(back, earlier *permit) bool {
	users := everyone(c.As) || c.namesAll(earlier.whom)

	return users && (!earlier.grouped || everyone(c.AsGroups)) || back.as == earlier.as || back.asRoot && earlier.onlyRoot
}

// whom returns the users that the commands run as, also when a setting names the one.
func (c *commands) whom(become string) []member {
	if len(c.As) == 0 && len(c.AsGroups) == 0 {
		return []member{{User: &become}}
	}

	return c.As
}

// namesAll reports whether the rule is for each of these users, as far as names tell.
func (c *commands) namesAll(users []member) bool {
	return len(users) > 0 && !slices.ContainsFunc(users, func(one member) bool {
		if one.Negated || one.User == nil || *one.User == "" || *one.User == everybody {
			return true
		}

		return decide(c.As, func(member *member) answer3 {
			if member.User == nil {
				return unclear
			}

			return answerOf(*member.User == everybody || strings.EqualFold(*member.User, *one.User))
		}) != certainly
	})
}

// become returns the users and groups that the commands run as, in a form that can be compared.
func (c *commands) become() string {
	text, err := json.Marshal([][]member{c.As, c.AsGroups})
	if err != nil {
		return ""
	}

	return string(text)
}

// givesNothing reports whether the commands run only as the user who asks, with no group but the own ones. Versions of
// sudo differ in when they allow that, and it makes no difference.
func (c *commands) givesNothing(who *person, become string) bool {
	if len(c.As) == 0 && len(c.AsGroups) == 0 {
		return become == who.name
	}

	return !slices.ContainsFunc(c.As, func(one member) bool { return !who.self(&one) }) &&
		!slices.ContainsFunc(c.AsGroups, func(one member) bool { return !who.has(&one) })
}

// self reports whether a member of a list of users to become is the one who asks. An empty name stands for that one.
func (p *person) self(one *member) bool {
	named := one.User != nil && (*one.User == "" || *one.User == p.name)

	return !one.Negated && (named || one.ID != nil && isNumber(p.id, *one.ID))
}

// has reports whether a member of a list of groups is one of the own ones.
func (p *person) has(one *member) bool {
	name := one.Group
	if one.User != nil {
		name = *one.User
	}

	return !one.Negated && slices.Contains(p.groups, name)
}

// onlyRoot reports whether the commands run as nobody but root.
func (c *commands) onlyRoot(become string) bool {
	if len(c.As) == 0 {
		return become == rootUser && len(c.AsGroups) == 0
	}

	return !slices.ContainsFunc(c.As, func(one member) bool {
		return (one.User == nil || *one.User != rootUser) && (one.ID == nil || *one.ID != 0)
	})
}

// asRoot reports whether the commands run as root. Without a list they run as the user that a setting names, and a list
// with an empty name stands for the user who asks.
func (l *ruleList) asRoot(rule *commands, become string) answer3 {
	if len(rule.As) > 0 {
		return decide(rule.As, l.root.is)
	}

	return answerOf(len(rule.AsGroups) == 0 && (become == rootUser || become == "#0"))
}

// everyone reports whether a list has all users or groups in it, and none that is left out.
func everyone(list []member) bool {
	return slices.ContainsFunc(list, func(one member) bool { return one.User != nil && *one.User == everybody || one.Group == everybody }) &&
		!slices.ContainsFunc(list, func(one member) bool { return one.Negated })
}

// holds reports whether the rule holds at this time. It can have a first and a last moment.
func (c *commands) holds(now time.Time) bool {
	const layout = `"20060102150405Z"`

	for _, option := range c.Options {
		first, err := time.Parse(layout, string(option["notbefore"]))
		if err == nil && !now.IsZero() && now.Before(first) {
			return false
		}

		last, err := time.Parse(layout, string(option["notafter"]))
		if err == nil && !now.IsZero() && now.After(last) {
			return false
		}
	}

	return true
}

// free reports whether the rule asks for no password. What it says itself goes before the settings.
func (c *commands) free(otherwise bool) bool {
	for _, option := range c.Options {
		if value, known := option[authenticate]; known {
			otherwise = string(value) == "false"
		}
	}

	return otherwise
}

// editor is the command that opens files in an editor. Without a path behind it the rule is for every file.
const editor = "sudoedit"

// listing is the word for the question what is allowed.
const listing = "list"

// isKnown reports whether a command is one of the forms that sudo has: all of them, a path, a pattern, or a name that
// sudo gives a meaning. What is left is a name for other commands that was never defined, or something new.
func (m *member) isKnown() bool {
	word, _, _ := strings.Cut(m.Command, " ")

	return word == everybody || word == editor || word == listing || strings.HasPrefix(word, "/") || strings.HasPrefix(word, "^")
}

func (m *member) name() string {
	// Every command, but only when it has this content.
	if m.Command == everybody && m.isDigest() {
		return "ALL with a digest"
	}

	return m.Command
}

var plainWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)

// strange names every word of a rule that this program does not understand.
func (c *commands) strange() []string {
	understood := []string{
		authenticate, "setenv", "noexec", "notbefore", "notafter", "intercept", "sudoedit_follow", "runcwd", "runchroot", "command_timeout",
		"log_input", "log_output", "log_stdin", "log_stdout", "log_stderr", "log_ttyin", "log_ttyout", "log_passwd", "send_mail", "role", "type",
		"apparmor_profile", "privs", "limitprivs",
	}

	var found []string

	add := func(word string) {
		if plainWord.MatchString(word) {
			found = append(found, "the word "+word+" in a rule is not understood")
		} else {
			found = append(found, "a word in a rule is not understood")
		}
	}

	for i := range c.What {
		if one := &c.What[i]; !one.isKnown() {
			add(one.Command)
		} else if strings.HasPrefix(one.Command, "^") {
			found = append(found, "a pattern in a rule can be for every command")
		}
	}

	for _, option := range c.Options {
		for name := range option {
			if !slices.Contains(understood, name) {
				add(name)
			}
		}
	}

	return found
}

// admin returns every way of an account to root, and a digest of the rules for sudo that hold for it. Without a digest
// the rules are not known.
func (l *ruleList) admin(one *person, given *grant, digest func(string) string) (admin []string, rules string) {
	if l.known && one.account != nil && digest != nil {
		rules = digest(strings.Join(given.rules, "\n") + "\n" + given.ways.password)
	}

	if one.id == "0" {
		return []string{rootUser}, rules
	}

	return append(given.rights(), l.powerful(one)...), rules
}

// rights names what the rules for sudo give. Everything has the rest in it.
func (g *grant) rights() []string {
	found := []string{}
	asked := g.asked()

	if g.everything {
		return append(found, "sudo"+asked[g.free])
	}

	edits, more := "", ""

	// The last rule that fits decides about the password.
	for i := range g.allowed {
		if one := &g.allowed[i]; one.command == editor && one.asRoot {
			edits = "sudo to edit every file" + asked[one.free]
		} else {
			more = "sudo for some commands"
		}
	}

	return slices.DeleteFunc(append(found, edits, more), func(way string) bool { return way == "" })
}

// asked names the one whose password sudo asks for when a rule is not free of that, and it is somebody else.
func (g *grant) asked() map[bool]string {
	if g.ways.password == "" || g.ways.password == g.who.name {
		return nil
	}

	return map[bool]string{false: " with the password of " + safe.Line(g.ways.password)}
}

// powerful returns the groups that make their members administrators without a rule. Some usually have a rule, and
// count when the rules are not known.
func (l *ruleList) powerful(one *person) []string {
	all := []string{"docker", "lxd", "incus-admin", "disk", "libvirt", "microk8s", "kmem"}
	if !l.known {
		all = append(all, "sudo", "wheel", "admin")
	}

	var found []string

	add := func(group string) {
		if way := "group " + safe.Line(group); !slices.Contains(found, way) {
			found = append(found, way)
		}
	}

	for _, group := range one.groups {
		if slices.Contains(all, group) || slices.Contains(l.docker, group) {
			add(group)
		}
	}

	for i, id := range one.groupIDs {
		if slices.Contains(l.docker, id) {
			add(one.groupNames[i])
		}
	}

	return found
}

// fold compares a name with a pattern of the shell, where the case of letters means nothing.
func fold(pattern, name string) answer3 {
	fits, err := path.Match(strings.ToLower(strings.ReplaceAll(pattern, "[!", "[^")), strings.ToLower(name))
	if err != nil {
		return unclear
	}

	return answerOf(fits)
}
