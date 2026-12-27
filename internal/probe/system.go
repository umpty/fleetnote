package probe

import (
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/support"
)

// none is what several programs answer when there is nothing.
const none = "none"

func operatingSystem(section *section) *server.System {
	names := lines(section.main().text())

	release := settings(section.find("release").text())
	if len(release) == 0 {
		release = settings(section.find("release of the vendor").text())
	}

	system := &server.System{
		ID:        safe.Line(release["ID"]),
		Version:   safe.Line(release["VERSION_ID"]),
		Name:      safe.Line(release["PRETTY_NAME"]),
		Container: safe.Line(firstLine(section.find("container").text())),
	}
	if system.Container == none {
		system.Container = ""
	}

	const kernel, machine = 1, 3
	if len(names) > machine {
		system.Kernel = safe.Line(names[kernel])
		system.Architecture = safe.Line(names[machine])
	}

	if system.Name == "" {
		system.Name = "Linux"
	}

	term := support.Find(support.Release{
		ID:         release["ID"],
		Version:    release["VERSION_ID"],
		Name:       release["NAME"],
		Ends:       release["SUPPORT_END"],
		IsExtended: firstLine(section.find("extended").text()) == "yes",
	})
	system.Rolling = term.Rolling
	system.SupportEnds = term.Ends
	system.ExtendedEnds = term.ExtendedEnds
	system.Support = term.Note
	system.SupportSold = term.Sold

	// Debian writes the point release in a file of its own.
	if point := firstLine(section.find("debian").text()); release["ID"] == "debian" && strings.HasPrefix(point, system.Version+".") {
		system.Version = safe.Line(point)
		system.Name = strings.Replace(system.Name, release["VERSION_ID"], system.Version, 1)
	}

	return system
}

// settings reads lines such as NAME="Debian GNU/Linux" without running them.
func settings(text string) map[string]string {
	found := map[string]string{}

	for _, line := range lines(text) {
		name, value, valid := strings.Cut(line, "=")
		if !valid || strings.HasPrefix(name, "#") {
			continue
		}

		if len(value) > 1 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}

		found[name] = value
	}

	return found
}
