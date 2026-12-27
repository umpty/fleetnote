package probe

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

func (r *reader) restart() {
	const topic = "restart"

	section := r.answer.get(topic)
	if section == nil {
		return
	}

	reasons := r.asked(section)
	if why := r.undecided(section, reasons); why != "" {
		r.unread(topic, why)

		return
	}

	installed := kernels(section)

	if reason := installed.newerThan(lines(r.answer.get("system").main().text())); reason != "" {
		reasons = append(reasons, reason)
	}

	since, silent := r.since(section)
	reasons = append(reasons, since...)

	switch {
	case len(reasons) > 0:
	case silent:
		return
	case !installed.include(r.server.System.Kernel):
		r.unread(topic, "the running kernel is not one that is installed here")

		return
	}

	r.server.Restart = &server.Restart{Needed: len(reasons) > 0, Reasons: reasons}
}

// undecided returns why nothing can be said about the kernel.
func (r *reader) undecided(section *section, reasons []string) string {
	if r.server.System.Container != "" && len(reasons) == 0 {
		return "a container runs the kernel of its host"
	}

	// The code of dpkg-query is 1 when there is no kernel.
	if packages := section.find("kernels"); packages != nil && !packages.is(codeNothing) {
		return packages.fault()
	}

	return ""
}

// since names the packages that rpm installed after the start, or tells that rpm is there and said nothing. Its code
// counts the names that are not installed, so only its silence tells that it failed.
func (r *reader) since(section *section) (reasons []string, silent bool) {
	answer := section.find("since")

	switch clock := r.server.Clock; {
	case answer == nil:
		return nil, false
	case firstLine(answer.text()) == "":
		r.unread("restart", cmp.Or(answer.fault(), "rpm gave no answer"))

		return nil, true
	case clock == nil || clock.BootedAt == nil:
		return nil, false
	default:
		return installedSince(answer.text(), *clock.BootedAt), false
	}
}

// asked returns the wish of the system itself, which Debian and Ubuntu write in a file.
func (*reader) asked(section *section) []string {
	const shown = 3

	if firstLine(section.main().text()) != "required" {
		return []string{}
	}

	reason := "the system asks for it"
	if packages := lines(section.find("packages").text()); len(packages) > 0 {
		reason += ", because of " + strings.Join(safe.Lines(packages[:min(len(packages), shown)]), ", ")
	}

	return []string{reason}
}

// kernelList holds the installed releases of the kernel, with the version of the package when dpkg tells it.
type kernelList struct {
	versions map[string]string
	packaged bool
}

func kernels(section *section) kernelList {
	list := kernelList{versions: map[string]string{}}

	for _, line := range lines(section.find("kernels").text()) {
		words := strings.Fields(line)

		const state, name, version, count = 0, 1, 2, 3
		if len(words) != count || words[state] != "installed" {
			continue
		}

		release := strings.TrimPrefix(strings.TrimPrefix(words[name], "linux-image-"), "unsigned-")
		if versionPart(release) != "" && !strings.HasSuffix(release, "-dbg") {
			list.versions[release] = words[version]
			list.packaged = true
		}
	}

	if !list.packaged {
		for _, release := range lines(section.find("modules").text()) {
			list.versions[release] = ""
		}
	}

	return list
}

// newerThan compares the running kernel with the installed ones of the same flavour.
func (k kernelList) newerThan(system []string) string {
	const release, build, count = 1, 2, 3
	if len(system) < count || len(k.versions) == 0 {
		return ""
	}

	running := system[release]

	version, known := k.versions[running]
	if !known && k.include(running) {
		return "the running kernel " + safe.Line(running) + " is no longer installed"
	}

	// Debian keeps the name of a release over some updates, and tells the version of the package in the name of the build.
	if known && k.packaged && strings.Contains(system[build], " Debian ") && !slices.Contains(strings.Fields(system[build]), version) {
		return "kernel " + safe.Line(version) + " is installed and an older build is running"
	}

	if newest := k.newest(running); newest != running {
		return "kernel " + safe.Line(newest) + " is installed and " + safe.Line(running) + " is running"
	}

	return ""
}

// include reports whether a kernel of this flavour is installed. A provider can start another one from outside.
func (k kernelList) include(running string) bool {
	for release := range k.versions {
		if flavour(release) == flavour(running) {
			return true
		}
	}

	return false
}

// newest returns the newest installed kernel of the same flavour.
func (k kernelList) newest(running string) string {
	newest := running

	for other := range k.versions {
		if flavour(other) == flavour(running) && compareReleases(other, newest) > 0 {
			newest = other
		}
	}

	return newest
}

var (
	versionPattern = regexp.MustCompile(`^\d[\d.]*([-+.]\d+)*`)
	digitsPattern  = regexp.MustCompile(`\d+`)
)

func versionPart(release string) string {
	return versionPattern.FindString(release)
}

// flavour returns the letters behind the version, such as -amd or -lts. The numbers in them can change with an update,
// as in .el9_5 or -arch1-2.
func flavour(release string) string {
	return digitsPattern.ReplaceAllString(strings.TrimPrefix(release, versionPart(release)), "")
}

func compareReleases(a, b string) int {
	return slices.Compare(numbers(versionPart(a)), numbers(versionPart(b)))
}

func numbers(text string) []int {
	words := strings.FieldsFunc(text, func(symbol rune) bool { return symbol < '0' || symbol > '9' })
	values := make([]int, len(words))

	for i, word := range words {
		// A number that is too large becomes the largest one, which is right for a comparison.
		values[i], _ = strconv.Atoi(word) //nolint:errcheck // see above
	}

	return values
}

// installedSince names the packages that a running system keeps using in their old version until it restarts.
func installedSince(text string, booted time.Time) []string {
	type row struct {
		name string
		at   uint64
	}

	var newer []row

	for _, line := range lines(text) {
		when, name := cutWord(line)
		if at, valid := number64(when); valid && moment(at).After(booted) {
			newer = append(newer, row{name: name, at: at})
		}
	}

	slices.SortFunc(newer, func(a, b row) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.at, b.at)) })

	reasons := make([]string, len(newer))
	for i, one := range newer {
		reasons[i] = safe.Line(one.name) + " was installed after the start"
	}

	return reasons
}
