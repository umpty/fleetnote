package probe

import (
	"bytes"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
)

const sudoTopic = "rules for sudo"

// ruleList is what cvtsudoers makes of the rules for sudo. It has read every file that is included.
type ruleList struct {
	known    bool
	specs    []spec
	defaults []defaults
	aliases  aliases
	host     host
	root     person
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
}

type aliases struct {
	Users    map[string][]member `json:"User_Aliases"`
	Become   map[string][]member `json:"Runas_Aliases"`
	Hosts    map[string][]member `json:"Host_Aliases"`
	Commands map[string][]member `json:"Command_Aliases"`
}

// resolve puts the members of a list in the place of the name that stands for them. A name without a list counts as a
// plain word, as it does for sudo.
func (a *aliases) resolve(list []member, deeper int) []member {
	found := make([]member, 0, len(list))

	for _, one := range list {
		word, inner, known := a.look(&one)
		if !known || deeper == 0 || len(found) > mostRows {
			word.Negated = one.Negated
			found = append(found, word)

			continue
		}

		for _, each := range a.resolve(inner, deeper-1) {
			each.Negated = each.Negated != one.Negated
			found = append(found, each)
		}
	}

	return found
}

// deepest is how often a name can stand for another one.
const deepest = 8

func (a *aliases) look(one *member) (word member, inner []member, known bool) {
	switch {
	case one.UserAlias != "":
		word, inner = member{User: &one.UserAlias}, a.Users[one.UserAlias]
	case one.BecomeAlias != "":
		word, inner = member{User: &one.BecomeAlias}, a.Become[one.BecomeAlias]
	case one.HostAlias != "":
		word, inner = member{Host: one.HostAlias}, a.Hosts[one.HostAlias]
	case one.CommandAlias != "":
		word, inner = member{Command: one.CommandAlias}, a.Commands[one.CommandAlias]
	default:
		return *one, nil, false
	}

	return word, inner, inner != nil
}

// person is an account with all its groups.
type person struct {
	*account

	groups   []string
	groupIDs []string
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
func (r *reader) sudoers(section *section, root person) ruleList {
	if section.find("doas") != nil {
		r.unread("rules for doas", "they are not read")
	}

	given := section.find("sudoers")
	if !r.server.Login.Root || given == nil {
		return ruleList{known: r.server.Login.Root}
	}

	type document struct {
		aliases

		Specs    []spec     `json:"User_Specs"`
		Defaults []defaults `json:"Defaults"`
	}

	var rules, become document

	for _, part := range []struct {
		item *item
		into *document
	}{{given, &rules}, {section.find("sudoers become"), &become}} {
		if !r.whole(part.item, sudoTopic) {
			return ruleList{}
		}

		// It writes nothing at all when there is nothing of what it was asked for.
		if strings.TrimSpace(part.item.body) == "" {
			continue
		}

		if err := json.Unmarshal([]byte(part.item.body), part.into); err != nil {
			r.unread(sudoTopic, noSenseReason)

			return ruleList{}
		}
	}

	for i := range become.Defaults {
		become.Defaults[i].become = true
	}

	list := ruleList{
		known: true, specs: rules.Specs, aliases: rules.aliases, defaults: slices.Concat(rules.Defaults, become.Defaults), host: r.host(section), root: root,
	}
	for i := range list.specs {
		one := &list.specs[i]
		one.Users, one.Hosts = list.aliases.resolve(one.Users, deepest), list.aliases.resolve(one.Hosts, deepest)
	}

	for i := range list.defaults {
		list.defaults[i].For = list.aliases.resolve(list.defaults[i].For, deepest)
	}

	if r.server.Clock != nil {
		list.now = r.server.Clock.Server
	}

	list.host.elsewhere = slices.ContainsFunc(list.defaults, func(one defaults) bool { return one.has("fqdn") })

	return list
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
	// asRoot says that it can run as root, onlyRoot that it runs as nobody else, and grouped that it can run with a
	// group that the user does not have.
	asRoot, onlyRoot, grouped bool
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
	if json.Unmarshal(raw, &rule) != nil || !rule.holds(l.now) {
		return
	}

	for _, part := range []*[]member{&rule.As, &rule.AsGroups, &rule.What} {
		*part = l.aliases.resolve(*part, deepest)
	}

	// The rule as it stands has more than is read here, and the one that is read has what its names stand for.
	var plain bytes.Buffer

	text, err := json.Marshal(rule)
	if json.Compact(&plain, raw) == nil && err == nil {
		given.rules = append(given.rules, plain.String()+string(text))
	}

	asRoot := l.asRoot(&rule, given.ways.become)
	if asRoot == unclear {
		given.doubts = append(given.doubts, "whether a rule is for root is not known")
	}

	as := permit{asRoot: asRoot == certainly, as: rule.become(), onlyRoot: rule.onlyRoot(given.ways.become), grouped: rule.addsGroup(given.who)}

	for i := range rule.What {
		as.command = rule.What[i].Command

		// Anything else is a name for other commands that was never defined.
		if as.command != everybody && !strings.Contains(as.command, "/") {
			continue
		}

		if rule.What[i].Negated {
			given.take(&rule, as)
		} else {
			given.give(&rule, as)
		}
	}
}

func (g *grant) give(rule *commands, one permit) {
	g.allowed = append(g.allowed, one)

	if one.command == everybody && one.asRoot {
		g.everything = true
		g.free = rule.free(g.ways.free)
	}
}

// take takes back the commands that a rule forbids.
func (g *grant) take(rule *commands, back permit) {
	all := back.command == everybody
	g.everything = g.everything && (!all || !back.asRoot)

	covers := func(earlier permit) bool {
		return everyone(rule.As) && (!earlier.grouped || everyone(rule.AsGroups)) || back.as == earlier.as || back.asRoot && earlier.onlyRoot
	}

	g.allowed = slices.DeleteFunc(g.allowed, func(earlier permit) bool {
		return (all || back.command == earlier.command) && covers(earlier)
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

// addsGroup reports whether the commands can run with a group that the user does not have. One of the own groups counts
// for sudo as a part of the user, also in a rule that names no group.
func (c *commands) addsGroup(who *person) bool {
	if len(c.As) > 1 || len(c.As) == 1 && (c.As[0].User == nil || *c.As[0].User != "") {
		return len(c.AsGroups) > 0
	}

	return slices.ContainsFunc(c.AsGroups, func(one member) bool {
		return one.Negated || !slices.ContainsFunc(who.groups, func(name string) bool { return one.User != nil && *one.User == name || one.Group == name })
	})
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
		if value, known := option["authenticate"]; known {
			otherwise = string(value) == "false"
		}
	}

	return otherwise
}

// admin returns what makes an account an administrator, and a digest of the rules for sudo that hold for it. Without
// a digest the rules are not known.
func (l *ruleList) admin(one *person, given *grant, digest func(string) string) (admin, rules string) {
	if l.known && one.account != nil && digest != nil {
		rules = digest(strings.Join(given.rules, "\n") + "\n" + given.ways.password)
	}

	switch {
	case one.id == "0":
		return rootUser, rules
	case given.everything:
		return given.everythingAs(one.name), rules
	case len(given.allowed) > 0:
		return "sudo for some commands", rules
	default:
		return l.powerful(one.groups), rules
	}
}

// everythingAs names sudo, and the one whose password it asks for when that is another one.
func (g *grant) everythingAs(name string) string {
	if g.free || g.ways.password == "" || g.ways.password == name {
		return "sudo"
	}

	return "sudo with the password of " + safe.Line(g.ways.password)
}

// powerful returns the first group that makes its members administrators without a rule. Some usually have a rule, and
// count when the rules are not known.
func (l *ruleList) powerful(groups []string) string {
	all := []string{"docker", "lxd", "incus-admin", "disk"}
	if !l.known {
		all = append(all, "sudo", "wheel", "admin")
	}

	for _, group := range groups {
		if slices.Contains(all, group) {
			return "group " + safe.Line(group)
		}
	}

	return ""
}

// fold compares a name with a pattern of the shell, where the case of letters means nothing.
func fold(pattern, name string) answer3 {
	fits, err := path.Match(strings.ToLower(strings.ReplaceAll(pattern, "[!", "[^")), strings.ToLower(name))
	if err != nil {
		return unclear
	}

	return answerOf(fits)
}
