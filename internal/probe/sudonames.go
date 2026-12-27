package probe

// aliases are the names that stand for a list.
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

	for i := range list {
		word, inner, known := a.look(&list[i])
		if !known || deeper == 0 || len(found) > mostRows {
			word.Negated = list[i].Negated
			found = append(found, word)

			continue
		}

		inner = a.resolve(inner, deeper-1)
		for at := range inner {
			inner[at].Negated = inner[at].Negated != list[i].Negated
		}

		found = append(found, inner...)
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

// resolve puts lists in the place of names in everything but the commands.
func (l *ruleList) resolve() {
	for i := range l.specs {
		one := &l.specs[i]
		one.Users, one.Hosts = l.aliases.resolve(one.Users, deepest), l.aliases.resolve(one.Hosts, deepest)
	}

	for i := range l.defaults {
		l.defaults[i].For = l.aliases.resolve(l.defaults[i].For, deepest)
	}
}
