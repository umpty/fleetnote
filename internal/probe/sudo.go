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

// ruleList is what cvtsudoers makes of the rules for sudo. It has read every file that is included and resolved every
// name that stands for others.
type ruleList struct {
	known    bool
	specs    []spec
	defaults []defaults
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
		known: true, specs: rules.Specs, defaults: slices.Concat(rules.Defaults, become.Defaults), host: r.host(section), root: root,
	}
	if r.server.Clock != nil {
		list.now = r.server.Clock.Server
	}

	list.host.elsewhere = slices.ContainsFunc(list.defaults, func(one defaults) bool { return one.has("fqdn") })

	return list
}

// grant is what the rules give one user on this server.
type grant struct {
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
	// onlyRoot says that it runs as nobody else, and grouped that it can run with another group.
	onlyRoot, grouped bool
}

// grant follows all rules in their order, because a later one can take back what an earlier one gave.
func (l *ruleList) grant(one *person) grant {
	given := grant{ways: l.ways(one)}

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

	var plain bytes.Buffer
	if json.Compact(&plain, raw) == nil {
		given.rules = append(given.rules, plain.String())
	}

	asRoot := l.asRoot(&rule, given.ways.become)
	if asRoot == unclear {
		given.doubts = append(given.doubts, "whether a rule is for root is not known")
	}

	as := permit{as: rule.become(), onlyRoot: rule.onlyRoot(given.ways.become), grouped: len(rule.AsGroups) > 0}

	for i := range rule.What {
		one := &rule.What[i]
		as.command = one.Command

		switch {
		case !strings.Contains(one.Command, "/") && one.Command != everybody:
			// It is a name for other commands that was never defined.
		case one.Negated:
			given.everything = given.everything && (one.Command != everybody || asRoot != certainly)
			given.allowed = slices.DeleteFunc(given.allowed, func(earlier permit) bool {
				covers := rule.asEverybody() && (!earlier.grouped || everyone(rule.AsGroups)) || as.as == earlier.as || asRoot == certainly && earlier.onlyRoot

				return covers && (one.Command == everybody || one.Command == earlier.command)
			})
		default:
			given.allowed = append(given.allowed, as)

			if one.Command == everybody && asRoot == certainly {
				given.everything = true
				given.free = rule.free(given.ways.free)
			}
		}
	}
}

// become returns the users and groups that the commands run as, in a form that can be compared.
func (c *commands) become() string {
	text, err := json.Marshal([][]member{c.As, c.AsGroups})
	if err != nil {
		return ""
	}

	return string(text)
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

func (c *commands) asEverybody() bool {
	return everyone(c.As)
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
	case given.everything && !given.free && given.ways.password != "" && given.ways.password != one.name:
		return "sudo with the password of " + safe.Line(given.ways.password), rules
	case given.everything:
		return "sudo", rules
	case len(given.allowed) > 0:
		return "sudo for some commands", rules
	default:
		return l.powerful(one.groups), rules
	}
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
