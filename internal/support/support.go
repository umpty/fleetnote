// Package support knows until when a release of a system gets security updates.
package support

import (
	_ "embed"
	"strings"

	"github.com/umpty/fleetnote/internal/server"
)

//go:embed dates.tsv
var table string

const (
	none    = "-"
	rolling = "rolling"
)

// Release is what a system says about itself.
type Release struct {
	ID      string
	Version string
	Name    string
	// Ends is the end of support that the system itself names, if it does.
	Ends string
	// IsExtended says that the system gets the updates that are not for everybody.
	IsExtended bool
}

// Term is the time during which a release is supported.
type Term struct {
	Rolling      bool
	Ends         *server.Date
	ExtendedEnds *server.Date
	Note         string
	// Sold says that others sell updates after the end, and that the system does not tell whether it gets them.
	Sold bool
}

// Date returns the day on which the table was made.
func Date() string {
	day, _, _ := strings.Cut(strings.TrimPrefix(table, "# "), " ")

	return day
}

// Find returns the term of a release. All of it is empty when the release is not known.
func Find(release Release) Term {
	id := known(release)
	if id == rolling {
		return Term{Rolling: true}
	}

	for line := range strings.Lines(table) {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if fields[0] == id && matches(release.Version, fields[1]) {
			return term(release, id, fields)
		}
	}

	return Term{Ends: day(release.Ends)}
}

// known returns the name of the system in the table.
func known(release Release) string {
	switch id := release.ID; id {
	case "arch", "archarm", "artix", "cachyos", "endeavouros", "gentoo", "kali", "manjaro", "opensuse-tumbleweed", "void":
		return rolling
	case "raspbian":
		return "debian"
	case "centos":
		if strings.Contains(release.Name, "Stream") {
			return "centos-stream"
		}

		return id
	case "alpine":
		if strings.Contains(release.Version, "_") {
			return rolling
		}

		return id
	default:
		return id
	}
}

// matches reports whether 9.6 is a version of 9. But 3.2 is not one of 3.20.
func matches(version, known string) bool {
	return version == known || strings.HasPrefix(version, known+".")
}

func term(release Release, id string, fields []string) Term {
	const regular, ends, extended = 2, 3, 4

	found := Term{Ends: day(fields[ends])}

	if release.IsExtended {
		found.ExtendedEnds = day(fields[extended])
	}

	switch {
	case id == "debian" && fields[regular] != fields[ends]:
		found.Note = "by the LTS team from " + fields[regular]
	case (id == "rhel" || id == "ol") && fields[extended] != none:
		found.Sold = true
		found.Note = "for those who buy extended support until " + fields[extended]
	case id == "ubuntu" && fields[extended] != none:
		found.Note = "with Ubuntu Pro until " + fields[extended]
	default:
	}

	return found
}

func day(text string) *server.Date {
	date, err := server.ParseDate(text)
	if err != nil {
		return nil
	}

	return &date
}
