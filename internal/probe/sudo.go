package probe

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
)

const sudoTopic = "rules for sudo"

// ruleList is what cvtsudoers makes of the rules for sudo. It has read every file that is included and resolved every
// name that stands for others.
type ruleList struct {
	known bool
	// rootPassword says that sudo asks for the password of root, so that a rule alone gives no power.
	rootPassword bool
	specs        []spec
	host         string
}

type defaults struct {
	Options []map[string]json.RawMessage `json:"Options"`
}

type spec struct {
	Users    []member          `json:"User_List"`
	Hosts    []member          `json:"Host_List"`
	Commands []json.RawMessage `json:"Cmnd_Specs"`
}

// member is one of the ways to name a user, a group or a host.
type member struct {
	User     string `json:"username"`
	ID       *int64 `json:"userid"`
	Group    string `json:"usergroup"`
	GroupID  *int64 `json:"usergid"`
	Host     string `json:"hostname"`
	Command  string `json:"command"`
	Negated  bool   `json:"negated"`
	Netgroup string `json:"netgroup"`
}

type commands struct {
	As   []member `json:"runasusers"`
	What []member `json:"Commands"`
}

const everybody = "ALL"

// sudoers reads the rules as root. Rules that hold for a kind of member that is not resolved here are named.
func (r *reader) sudoers(section *section) ruleList {
	if section.find("doas") != nil {
		r.unread("rules for doas", "they are not read")
	}

	item := section.find("sudoers")
	if !r.server.Login.Root || item == nil {
		return ruleList{known: r.server.Login.Root}
	}

	if !r.whole(item, sudoTopic) {
		return ruleList{}
	}

	var document struct {
		Specs    []spec     `json:"User_Specs"`
		Defaults []defaults `json:"Defaults"`
	}

	if err := json.Unmarshal([]byte(item.body), &document); err != nil {
		r.unread(sudoTopic, noSenseReason)

		return ruleList{}
	}

	r.unclearRules(document.Specs)

	list := ruleList{known: true, specs: document.Specs, host: r.hostName()}

	for _, one := range document.Defaults {
		list.rootPassword = list.rootPassword || slices.ContainsFunc(one.Options, asksForRoot)
	}

	return list
}

// asksForRoot reports whether a setting makes sudo ask for the password of root instead of that of the user.
func asksForRoot(option map[string]json.RawMessage) bool {
	return string(option["targetpw"]) == "true" || string(option["rootpw"]) == "true"
}

func (r *reader) unclearRules(specs []spec) {
	unclear := func(one member) bool {
		return one.User == "" && one.ID == nil && one.Group == "" && one.GroupID == nil
	}
	elsewhere := func(one member) bool { return one.Host == "" }

	for _, one := range specs {
		if slices.ContainsFunc(one.Users, unclear) {
			r.unread("rules for sudo for a netgroup", "who is in it is not known here")
		}

		if slices.ContainsFunc(one.Hosts, elsewhere) {
			r.unread("rules for sudo for an address", "whether they hold here is not known")
		}
	}
}

func (r *reader) hostName() string {
	names := lines(r.answer.get("system").main().text())

	const name = 4
	if len(names) > name {
		return names[name]
	}

	return ""
}

// admin returns what makes an account an administrator, and a digest of the rules for sudo that hold for it. Without
// a digest the rules are not known.
func (l ruleList) admin(one *account, groups []string, r *reader) (admin, digest string) {
	mine, everything := l.of(one, groups)

	if l.known && r.server.Login.Root {
		digest = r.digest(strings.Join(mine, "\n"))
	}

	switch {
	case one.id == "0":
		return rootUser, digest
	case everything && l.rootPassword:
		return "sudo with the password of root", digest
	case everything:
		return "sudo", digest
	case len(mine) > 0:
		return "sudo for some commands", digest
	default:
		return l.powerful(groups), digest
	}
}

// of returns the rules that hold for an account, and whether one of them allows everything.
func (l ruleList) of(one *account, groups []string) (mine []string, everything bool) {
	for _, spec := range l.specs {
		if !spec.holds(one, groups, l.host) {
			continue
		}

		for _, raw := range spec.Commands {
			mine = append(mine, string(raw))
			everything = everything || isEverything(raw)
		}
	}

	return mine, everything
}

// powerful returns the first group that makes its members administrators without a rule. Some usually have a rule, and
// count when the rules are not known.
func (l ruleList) powerful(groups []string) string {
	all := []string{"docker", "lxd", "incus-admin"}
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

// holds reports whether the rule is about this account on this host. The last member of a list that fits decides.
func (s spec) holds(one *account, groups []string, host string) bool {
	user, here := false, false

	for i := range s.Users {
		if member := &s.Users[i]; member.isAccount(one, groups) {
			user = !member.Negated
		}
	}

	for _, member := range s.Hosts {
		short, _, _ := strings.Cut(host, ".")
		if member.Host == everybody || host != "" && (strings.EqualFold(member.Host, host) || strings.EqualFold(member.Host, short)) {
			here = !member.Negated
		}
	}

	return user && here
}

func (m *member) isAccount(one *account, groups []string) bool {
	switch {
	case m.User != "":
		return m.User == everybody || m.User == one.name
	case m.ID != nil:
		return isNumber(one.id, *m.ID)
	case m.Group != "":
		return slices.Contains(groups, m.Group)
	case m.GroupID != nil:
		return isNumber(one.group, *m.GroupID)
	default:
		return false
	}
}

func isNumber(text string, number int64) bool {
	value, valid := number64(text)

	return valid && number >= 0 && value == uint64(number)
}

// isEverything reports whether a rule allows every command as root.
func isEverything(raw json.RawMessage) bool {
	var rule commands
	if json.Unmarshal(raw, &rule) != nil {
		return false
	}

	asRoot := len(rule.As) == 0

	for _, one := range rule.As {
		if one.User == everybody || one.User == rootUser || one.ID != nil && *one.ID == 0 {
			asRoot = !one.Negated
		}
	}

	all := false

	for _, one := range rule.What {
		if one.Command == everybody {
			all = !one.Negated
		}
	}

	return asRoot && all
}
