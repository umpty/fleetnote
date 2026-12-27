package probe

import (
	"encoding/json"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	updatesTopic = "updates"
	dnfName      = "dnf"
)

const noList = "the server holds no list of packages"

func (r *reader) updates() {
	section := r.answer.get(updatesTopic)
	if section == nil {
		return
	}

	if len(section.notes) > 0 {
		why := "the package manager gave no answer"
		if section.notes[0].code == "lists" {
			why = noList
		}

		r.unread(updatesTopic, why)

		return
	}

	if len(section.items) == 1 {
		r.unread(updatesTopic, "the package manager is not one of apt, dnf, apk and pacman")

		return
	}

	// The first part is named after the package manager, and holds the times of its lists.
	manager := section.items[1]

	found := waiting(manager.name, section)
	if found == nil {
		r.unread(updatesTopic, noList)

		return
	}

	found.ListedAt = newest(lines(manager.body))
	r.server.Updates = found
}

// waiting returns nil when the answer says that a list is missing.
func waiting(manager string, section *section) *server.Updates {
	switch manager {
	case "apt":
		return &server.Updates{Manager: manager, SecurityKnown: true, Waiting: apt(section.item("policy"))}
	case "dnf5":
		return dnf5(section)
	case dnfName:
		return dnf(section.item("packages"))
	case "apk":
		list := section.item("list")
		if strings.Contains(list, "WARNING:") || strings.Contains(list, "ERROR:") {
			return nil
		}

		return &server.Updates{Manager: manager, Waiting: apk(list)}
	default:
		return &server.Updates{Manager: manager, Waiting: pacman(section.item("list"))}
	}
}

// apt reads the version tables of apt-cache policy, which start with the name of a package at the start of a line.
func apt(policy string) []server.Update {
	found := []server.Update{}

	var table []string

	for _, line := range append(lines(policy), "end") {
		if line[0] == ' ' {
			table = append(table, line)

			continue
		}

		if len(found) > 0 {
			readTable(&found[len(found)-1], table)
		}

		table = nil

		found = append(found, server.Update{Name: safe.Line(strings.TrimSuffix(line, ":"))})
	}

	return found[:len(found)-1]
}

// readTable fills in one update. It is for security when a version above the installed one comes from a security
// archive, also when a newer one from elsewhere is in front of it.
func readTable(update *server.Update, table []string) {
	for _, line := range table {
		words := strings.Fields(line)

		switch {
		case len(words) == 0:
		case words[0] == "***":
			return
		case words[0] == "Installed:":
			update.Installed = safe.Line(words[len(words)-1])
		case words[0] == "Candidate:":
			update.Available = safe.Line(words[len(words)-1])
		case len(words) > 2 && securityArchive(words[1], words[2]):
			update.Security = true
		}
	}
}

func securityArchive(address, suite string) bool {
	name, _, _ := strings.Cut(suite, "/")

	return strings.HasSuffix(name, "-security") || strings.Contains(suite, "/updates/") && strings.Contains(address, "security")
}

func dnf(text string) *server.Updates {
	found := &server.Updates{Manager: dnfName, Waiting: []server.Update{}}

	for _, line := range lines(text) {
		words := strings.Fields(line)

		const key, installed, available, urgent, count = 1, 2, 3, 4, 5

		switch {
		case line == "advisories":
			found.SecurityKnown = true
		case len(words) == count && words[0] == "package":
			update := server.Update{
				Name: safe.Line(words[key]), Available: safe.Line(words[available]), Security: words[urgent] == "True",
			}
			if words[installed] != "-" {
				update.Installed = safe.Line(words[installed])
			}

			found.Waiting = append(found.Waiting, update)
		}
	}

	return found
}

func dnf5(section *section) *server.Updates {
	found := &server.Updates{Manager: dnfName, Waiting: []server.Update{}}
	found.SecurityKnown = strings.Contains(section.item("dnf5"), "updateinfo")

	const name, arch, version, count = 0, 1, 2, 3

	installed := map[string]string{}

	for _, line := range lines(section.item("installed")) {
		if words := strings.Fields(line); len(words) == count {
			installed[words[name]+"."+words[arch]] = strings.TrimPrefix(words[version], "0:")
		}
	}

	urgent := map[string]bool{}
	for _, one := range upgrades(section.item("security")) {
		urgent[one.key()] = true
	}

	for _, one := range upgrades(section.item("all")) {
		found.Waiting = append(found.Waiting, server.Update{
			Name:      safe.Line(one.key()),
			Installed: safe.Line(installed[one.key()]),
			Available: safe.Line(one.Version),
			Security:  urgent[one.key()],
		})
	}

	return found
}

type upgrade struct {
	Name    string `json:"name"`
	Arch    string `json:"arch"`
	Version string `json:"evr"`
}

func (u upgrade) key() string {
	return u.Name + "." + u.Arch
}

func upgrades(text string) []upgrade {
	var document struct {
		Upgrades []upgrade `json:"upgrades"`
	}

	if err := json.Unmarshal([]byte(text), &document); err != nil {
		return nil
	}

	return document.Upgrades
}

// apk reads lines such as "busybox-1.38.0-r13 aarch64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.38.0-r9]".
func apk(text string) []server.Update {
	waiting := []server.Update{}

	for _, line := range lines(text) {
		front, old, valid := strings.Cut(line, " [upgradable from: ")
		if !valid {
			continue
		}

		name, available := nameAndVersion(strings.Fields(front + " ")[0])
		_, installed := nameAndVersion(strings.TrimSuffix(old, "]"))
		waiting = append(waiting, server.Update{Name: safe.Line(name), Installed: safe.Line(installed), Available: safe.Line(available)})
	}

	return waiting
}

// nameAndVersion splits busybox-binsh-1.38.0-r13 before the last but one dash.
func nameAndVersion(text string) (name, version string) {
	front, release, valid := strings.CutLast(text, "-")
	if !valid {
		return text, ""
	}

	name, version, valid = strings.CutLast(front, "-")
	if !valid {
		return text, ""
	}

	return name, version + "-" + release
}

// pacman reads lines such as "linux 6.12.1-1 -> 6.12.2-1".
func pacman(text string) []server.Update {
	waiting := []server.Update{}

	for _, line := range lines(text) {
		words := strings.Fields(line)

		const name, installed, arrow, available = 0, 1, 2, 3
		if len(words) > available && words[arrow] == "->" {
			waiting = append(waiting, server.Update{
				Name: safe.Line(words[name]), Installed: safe.Line(words[installed]), Available: safe.Line(words[available]),
			})
		}
	}

	return waiting
}
