package probe

import (
	"bytes"
	"encoding/json"
	"math"
	"net/netip"
	"slices"
	"strings"
)

// host is what a rule for sudo can compare with: the name of the server and its addresses.
type host struct {
	name string
	// elsewhere says that sudo asks others for the full name.
	elsewhere bool
	// addresses hold the length of the network. Nil means that they are not known.
	addresses []netip.Prefix
}

func (r *reader) host(section *section) host {
	names := lines(r.answer.get("system").main().text())
	found := host{}

	const name = 4
	if len(names) > name {
		found.name = names[name]
	}

	list := section.find("addresses")
	if list.fault() != "" {
		return found
	}

	found.addresses = []netip.Prefix{}

	for _, line := range lines(list.text()) {
		// A line is such as "2: eth0    inet 10.0.0.7/24 brd 10.0.0.255 scope global eth0".
		words := strings.Fields(line)

		const card, address, count = 1, 3, 4
		if len(words) < count || words[card] == "lo" {
			continue
		}

		if one, err := netip.ParsePrefix(words[address]); err == nil {
			found.addresses = append(found.addresses, one)
		}
	}

	return found
}

// is reports whether a member of a list means this server.
func (h *host) is(one *member) answer3 {
	switch {
	case one.Host == everybody:
		return certainly
	case one.Host != "":
		return h.named(one.Host)
	case one.Address != "":
		return h.at(one.Address)
	default:
		return unclear
	}
}

// named compares with the full name when the pattern has a dot, and with the first part of the name otherwise.
func (h *host) named(pattern string) answer3 {
	name := h.name

	switch dotted := strings.Contains(pattern, "."); {
	case h.name == "" || dotted && h.elsewhere:
		return unclear
	case !dotted:
		name, _, _ = strings.Cut(h.name, ".")
	}

	if !strings.ContainsAny(pattern, `*?[\`) {
		return answerOf(strings.EqualFold(pattern, name))
	}

	return fold(pattern, name)
}

// at compares with every address of the server: the address itself, its network, or a network that the rule gives.
func (h *host) at(text string) answer3 {
	if h.addresses == nil {
		return unclear
	}

	address, mask, hasMask := strings.Cut(text, "/")

	wanted, err := netip.ParseAddr(address)
	if err != nil {
		return unclear
	}

	bits := -1

	if hasMask {
		network, valid := maskBits(wanted, mask)
		if !valid {
			return unclear
		}

		bits = network
	}

	return answerOf(slices.ContainsFunc(h.addresses, func(own netip.Prefix) bool {
		if own.Addr().Is4() != wanted.Is4() {
			return false
		}

		if bits < 0 {
			return own.Addr() == wanted || own.Masked().Addr() == wanted
		}

		return netip.PrefixFrom(wanted, bits).Contains(own.Addr())
	}))
}

// maskBits reads a mask such as 24 or 255.255.255.0.
func maskBits(address netip.Addr, text string) (int, bool) {
	if bits, valid := number64(text); valid {
		const longest = 128
		if bits > longest || int(bits) > address.BitLen() {
			return 0, false
		}

		return int(bits), true
	}

	mask, err := netip.ParseAddr(text)
	if err != nil {
		return 0, false
	}

	full, _ := netip.AddrFromSlice(bytes.Repeat([]byte{math.MaxUint8}, mask.BitLen()/8)) //nolint:mnd // the bits of a byte
	for bits := range mask.BitLen() + 1 {
		if netip.PrefixFrom(full, bits).Masked().Addr() == mask {
			return bits, true
		}
	}

	return 0, false
}

// defaults are settings for sudo, for all or for some.
type defaults struct {
	For     []member                     `json:"Binding"`
	Options []map[string]json.RawMessage `json:"Options"`
	// become says that they are for the user that somebody becomes.
	become bool
}

func (d *defaults) has(name string) bool {
	return slices.ContainsFunc(d.Options, func(option map[string]json.RawMessage) bool { return string(option[name]) == "true" })
}

// ways are the settings that decide which password sudo asks for.
type ways struct {
	// password is the user whose password is asked for, and empty for that of the user who asks.
	password string
	// free says that none is asked for unless a rule says otherwise, and exempt that no rule can ask for one.
	free, exempt bool
	// become is the user that somebody becomes without naming one.
	become string
	doubts []string
}

// ways follows the settings in their order. Only those count that are bound to all, to this user, to this server, to
// root as the one to become, or to every command.
func (l *ruleList) ways(one *person) ways {
	set := choices{flags: map[string]bool{}, names: map[string]string{runasDefault: rootUser}}
	found := ways{}

	for i := range l.defaults {
		switch each := &l.defaults[i]; l.bound(each, one) {
		case certainly:
			set.follow(each)
		case unclear:
			if each.matters() {
				found.doubts = append(found.doubts, "whether a setting of sudo holds is not known")
			}
		case no:
		}
	}

	asks, known := set.flags[authenticate]
	found.free = known && !asks
	found.become = set.names[runasDefault]
	found.password = set.password()

	if exempt := set.names[exemptGroup]; exempt != "" && one.is(&member{Group: exempt}) == certainly {
		found.exempt = true
	}

	return found
}

const (
	authenticate = "authenticate"
	runasDefault = "runas_default"
	exemptGroup  = "exempt_group"
)

// choices are the last values of those that decide which password sudo asks for.
type choices struct {
	flags map[string]bool
	names map[string]string
}

// password returns the user whose password is asked for by the one who becomes root.
func (s *choices) password() string {
	switch {
	case s.flags["rootpw"]:
		return rootUser
	case s.flags["runaspw"]:
		return s.names[runasDefault]
	case s.flags["targetpw"]:
		return rootUser
	default:
		return ""
	}
}

func (s *choices) follow(each *defaults) {
	for _, option := range each.Options {
		for name, value := range option {
			switch text := ""; name {
			case "rootpw", "runaspw", "targetpw", authenticate:
				s.flags[name] = string(value) == "true"
			case runasDefault, exemptGroup:
				if json.Unmarshal(value, &text) == nil {
					s.names[name] = text
				}
			}
		}
	}
}

func (d *defaults) matters() bool {
	names := []string{"rootpw", "runaspw", "targetpw", authenticate, runasDefault, exemptGroup}

	return slices.ContainsFunc(d.Options, func(option map[string]json.RawMessage) bool {
		return slices.ContainsFunc(names, func(name string) bool { return option[name] != nil })
	})
}

// bound reports whether settings hold when a user asks for every command as root on this server.
func (l *ruleList) bound(each *defaults, one *person) answer3 {
	if len(each.For) == 0 {
		return certainly
	}

	who := one
	if each.become {
		who = &l.root
	}

	return decide(each.For, func(bound *member) answer3 {
		switch {
		case bound.Command != "":
			return answerOf(bound.Command == everybody)
		case bound.Host != "" || bound.Address != "":
			return l.host.is(bound)
		default:
			return who.is(bound)
		}
	})
}
