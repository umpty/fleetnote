package probe

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/umpty/fleetnote/internal/safe"
)

const secretAddress = "an address that is not shown"

var (
	plainScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)
	plainHost   = regexp.MustCompile(`^([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:\d{1,5})?$`)
	plainSuite  = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)?$`)
	// Some tools name a repository after its address, with signs such as _ in the place of others.
	nameOfAddress = regexp.MustCompile(`^(https?_+)?([A-Za-z0-9-]+\.)+[A-Za-z0-9-]+[_/]`)
)

// hostIn returns the server of an address. No other part of an address may get into the report, because a user, a
// password, a path and a query can each hold a secret. The names of files that are made of an address have that too.
func hostIn(address string) string {
	address = strings.Trim(address, `'"`)

	scheme, rest, isAddress := strings.Cut(address, "://")
	if !isAddress {
		scheme, rest, _ = strings.Cut(address, ":")
		if !strings.HasPrefix(rest, "/") || !plainScheme.MatchString(scheme) {
			return secretAddress
		}

		return safe.Line(scheme)
	}

	place, behind, _ := strings.Cut(rest, "/")
	place, _, _ = strings.Cut(place, "?")

	if place == "" {
		// An address without a server, such as file:///srv.
		if plainScheme.MatchString(scheme) {
			return safe.Line(scheme)
		}

		return secretAddress
	}

	place = strings.TrimSuffix(place[strings.LastIndex(place, "@")+1:], ":")

	// The sign for the end of a password can stand behind a slash that is a part of it.
	if strings.Contains(behind, "@") || !plainHost.MatchString(place) {
		return secretAddress
	}

	return safe.Line(place)
}

// suiteIn returns the server of an archive for apt and its suite, such as "deb.debian.org trixie-updates".
func suiteIn(address string) string {
	host := hostIn(address)

	_, behind, isArchive := strings.CutLast(strings.Trim(address, `'"`), "/dists/")
	if suite := strings.TrimSuffix(behind, "/InRelease"); isArchive && plainSuite.MatchString(suite) {
		return host + " " + safe.Line(suite)
	}

	return host
}

// repository is a source of packages for dnf or pacman.
type repository struct {
	name string
	// made says that a tool made the name out of the address, with a password that stands in it.
	made    bool
	address string
}

// show returns the name that somebody gave the repository. For one that is made of an address it is the server.
func (r *repository) show() string {
	host := ""
	if r.address != "" {
		host = hostIn(r.address)
	}

	switch {
	case !r.made && !nameOfAddress.MatchString(r.name) && (host == "" || !strings.Contains(letters(r.name), letters(host))):
		return safe.Line(r.name)
	case host == "":
		return "a repository"
	default:
		return host
	}
}

// letters leaves out the signs that tools put in the place of others.
func letters(text string) string {
	return strings.Map(func(sign rune) rune {
		if unicode.IsLetter(sign) || unicode.IsDigit(sign) {
			return unicode.ToLower(sign)
		}

		return -1
	}, text)
}
