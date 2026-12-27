package probe

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	updatesTopic  = "updates"
	managerApt    = "apt"
	managerDnf    = "dnf"
	managerDnf5   = "dnf5"
	managerApk    = "apk"
	managerPacman = "pacman"
	noLists       = "the server holds no list of packages"
	noSources     = "the server has no source of packages"
)

// updates reads what waits. Without a list it is not known, and with a part of the lists the missing ones are named.
func (r *reader) updates() {
	section := r.answer.get(updatesTopic)
	if section == nil {
		return
	}

	if len(section.items) == 1 {
		r.unread(updatesTopic, "the package manager is not one of apt, dnf, apk and pacman")

		return
	}

	// The first part is named after the package manager.
	manager, known := map[string]func(*reader, map[string]*item) *server.Updates{
		managerApt: (*reader).apt, managerDnf5: (*reader).dnf5, managerDnf: (*reader).dnf, managerApk: (*reader).apk, managerPacman: (*reader).pacman,
	}[section.items[1].name]
	if !known {
		return
	}

	found := manager(r, section.named)
	if found == nil {
		return
	}

	slices.Sort(found.Missing)

	for _, name := range found.Missing {
		r.unread("list of packages "+name, "the server does not have it")
	}

	if len(found.Waiting) > mostRows {
		r.unread("some updates", "there are too many")
		found.Waiting = found.Waiting[:mostRows]
	}

	r.server.Updates = found
}

// ready reports whether every item is whole.
func (r *reader) ready(said map[string]*item, names ...string) bool {
	for _, name := range names {
		if !r.whole(said[name], updatesTopic) {
			return false
		}
	}

	return true
}

// times reads the lines "SECONDS PATH", and returns the times by the name of the file.
func times(item *item) map[string]time.Time {
	found := map[string]time.Time{}

	for _, line := range lines(item.text()) {
		seconds, file, _ := strings.Cut(line, " ")
		if value, valid := number64(seconds); valid {
			found[path.Base(file)] = moment(value)
		}
	}

	return found
}

// oldest keeps the older of two times. The age of the lists is that of the one that was refreshed longest ago.
func oldest(before *time.Time, at time.Time) *time.Time {
	if before == nil || at.Before(*before) {
		return &at
	}

	return before
}

// apt compares the lists that the sources ask for with the ones that are there.
func (r *reader) apt(said map[string]*item) *server.Updates {
	if !r.ready(said, managerApt, "times", "files", "offered", "names") {
		return nil
	}

	found := &server.Updates{Manager: managerApt, SecurityKnown: true, Missing: []string{}, Waiting: []server.Update{}}
	releases := r.aptReleases(said, found)

	switch {
	case releases == 0:
		r.unread(updatesTopic, noSources)

		return nil
	case found.ListedAt == nil:
		r.unread(updatesTopic, noLists)

		return nil
	}

	if strings.TrimSpace(said["names"].text()) == "" {
		return found
	}

	if !r.ready(said, "policy") {
		return nil
	}

	found.Waiting = policy(said["policy"].text())

	return found
}

// aptReleases reads the addresses that apt would fetch, and counts the archives among them.
func (r *reader) aptReleases(said map[string]*item, found *server.Updates) int {
	touched := times(said["times"])
	missing := missingLists(said)
	labels := map[string]string{}
	count := 0

	for _, line := range r.rows(said[managerApt], "some sources of packages") {
		words := strings.Fields(line)

		const address, name, wordCount = 0, 1, 2
		if len(words) < wordCount || strings.HasPrefix(words[address], "'file:") || strings.HasPrefix(words[address], "'cdrom:") {
			continue
		}

		archive, isRelease := strings.CutSuffix(words[name], "InRelease")
		if isRelease {
			labels[archive] = suiteIn(words[address])
		}

		switch at, known := listedAt(touched, archive); {
		case !isRelease:
			if missing[words[name]] {
				found.Missing = append(found.Missing, archiveOf(labels, words[name], words[address]))
			}
		case known:
			count++
			found.ListedAt = oldest(found.ListedAt, at)
		default:
			count++
			found.Missing = append(found.Missing, labels[archive])
		}
	}

	return count
}

// archiveOf returns the server and the suite of the archive that a list belongs to. apt names the archive first.
func archiveOf(labels map[string]string, file, address string) string {
	longest := ""

	for archive := range labels {
		if strings.HasPrefix(file, archive) && len(archive) > len(longest) {
			longest = archive
		}
	}

	if longest == "" {
		return hostIn(address)
	}

	return labels[longest]
}

// listedAt returns when a list was refreshed, which cannot be after the last time that apt tried.
func listedAt(touched map[string]time.Time, archive string) (time.Time, bool) {
	at, known := touched[archive+"InRelease"]
	if !known {
		at, known = touched[archive+"Release"]
	}

	if tried, valid := touched["partial"]; valid && tried.Before(at) {
		at = tried
	}

	return at, known
}

// missingLists returns the lists that an archive offers and that are not there. The one for all architectures is part
// of the others.
func missingLists(said map[string]*item) map[string]bool {
	files := map[string]bool{}

	for _, name := range lines(said["files"].text()) {
		files[name] = true
		// A list can be kept in packed form.
		files[strings.TrimSuffix(name, path.Ext(name))] = true
	}

	missing := map[string]bool{}

	for _, line := range lines(said["offered"].text()) {
		release, list, _ := strings.Cut(line, " ")
		release = strings.TrimSuffix(strings.TrimSuffix(path.Base(release), "Release"), "In")

		if file := release + strings.ReplaceAll(list, "/", "_"); !files[file] && !strings.Contains(file, "_binary-all_") {
			missing[file] = true
		}
	}

	return missing
}

// policy reads the version tables of apt-cache policy, which start with the name of a package at the start of a line.
func policy(text string) []server.Update {
	found := []server.Update{}

	var table []string

	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")

		switch {
		case line == "":
		case line[0] == ' ':
			table = append(table, line)
		default:
			if len(found) > 0 {
				readTable(&found[len(found)-1], table)
			}

			table = nil

			found = append(found, server.Update{Name: safe.Line(strings.TrimSuffix(line, ":"))})
		}
	}

	if len(found) > 0 {
		readTable(&found[len(found)-1], table)
	}

	return found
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

func (r *reader) dnf(said map[string]*item) *server.Updates {
	answer := said[managerDnf]
	if !r.whole(answer, updatesTopic) {
		return nil
	}

	found := &server.Updates{Manager: managerDnf, Missing: []string{}, Waiting: []server.Update{}}
	whole := false

	for _, line := range lines(answer.text()) {
		if line == "whole" {
			whole = true
		} else {
			readDnf(found, strings.Fields(line))
		}
	}

	if !whole {
		r.unread(updatesTopic, "the package manager gave no answer")

		return nil
	}

	return r.withLists(found)
}

func readDnf(found *server.Updates, words []string) {
	const (
		key, installed, available, urgent = 1, 2, 3, 4
		listed                            = 2
		made, address                     = 2, 3
	)

	switch line := strings.Join(words[:min(1, len(words))], "") + " " + strconv.Itoa(len(words)); line {
	case "advisories 1":
		found.SecurityKnown = true
	case "missing 4":
		one := repository{name: words[key], made: words[made] == "made", address: strings.TrimPrefix(words[address], "-")}
		found.Missing = append(found.Missing, one.show())
	case "list 3":
		if at, valid := number64(words[listed]); valid {
			found.ListedAt = oldest(found.ListedAt, moment(at))
		}
	case "package 5":
		update := server.Update{Name: safe.Line(words[key]), Available: safe.Line(words[available]), Security: words[urgent] == "True"}
		if words[installed] != "-" {
			update.Installed = safe.Line(words[installed])
		}

		found.Waiting = append(found.Waiting, update)
	}
}

// withLists refuses an answer that is based on no list at all.
func (r *reader) withLists(found *server.Updates) *server.Updates {
	switch {
	case found.ListedAt != nil:
		return found
	case len(found.Missing) > 0:
		r.unread(updatesTopic, noLists)
	default:
		r.unread(updatesTopic, noSources)
	}

	return nil
}

func (r *reader) dnf5(said map[string]*item) *server.Updates {
	// The command ends with 100 when something waits.
	const waiting = 100

	for _, name := range []string{"all", "security"} {
		if item := said[name]; item.is(waiting) {
			item.code = codeOK
		}
	}

	if !r.ready(said, managerDnf5, "times", "all", "security", "installed") {
		return nil
	}

	found := &server.Updates{Manager: managerDnf, Missing: []string{}, Waiting: []server.Update{}}
	if !r.dnf5Lists(said, found) {
		return nil
	}

	all, valid := upgrades(said["all"].text())
	urgent, urgentValid := upgrades(said["security"].text())

	if !valid || !urgentValid {
		r.unread(updatesTopic, "the package manager gave no answer")

		return nil
	}

	security := map[string]bool{}
	for _, one := range urgent {
		security[one.key()] = true
	}

	installed := installedByRpm(said["installed"])

	for _, one := range all {
		found.Waiting = append(found.Waiting, server.Update{
			Name:      safe.Line(one.key()),
			Installed: safe.Line(installed[one.key()]),
			Available: safe.Line(one.Version),
			Security:  security[one.key()],
		})
	}

	return r.withLists(found)
}

func installedByRpm(item *item) map[string]string {
	found := map[string]string{}

	for _, line := range lines(item.text()) {
		const name, arch, version, count = 0, 1, 2, 3
		if words := strings.Fields(line); len(words) == count {
			found[words[name]+"."+words[arch]] = strings.TrimPrefix(words[version], "0:")
		}
	}

	return found
}

// dnf5Lists compares the repositories with the folders of lists, which are named after them with a hash behind it.
func (r *reader) dnf5Lists(said map[string]*item, found *server.Updates) bool {
	var repositories []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	if err := json.Unmarshal([]byte(said[managerDnf5].text()), &repositories); err != nil {
		r.unread(updatesTopic, "the package manager did not name its repositories")

		return false
	}

	addresses := pairs(said["addresses"])
	lists := map[string]time.Time{}

	for _, line := range lines(said["times"].text()) {
		seconds, file, _ := strings.Cut(line, " ")
		folder := path.Base(path.Dir(path.Dir(file)))
		id, _, _ := strings.CutLast(folder, "-")

		value, valid := number64(seconds)
		if !valid {
			continue
		}

		if strings.Contains(path.Base(file), "updateinfo") {
			found.SecurityKnown = true
		}

		if at := moment(value); strings.Contains(path.Base(file), "primary.xml") && at.After(lists[id]) {
			lists[id] = at
		}
	}

	for _, one := range repositories {
		if at, known := lists[one.ID]; known {
			found.ListedAt = oldest(found.ListedAt, at)
		} else {
			missing := repository{name: one.ID, made: strings.Contains(one.Name, "config-manager") || strings.Contains(one.Name, "://"), address: addresses[one.ID]}
			found.Missing = append(found.Missing, missing.show())
		}
	}

	return true
}

// pairs reads lines with a name and what belongs to it.
func pairs(item *item) map[string]string {
	found := map[string]string{}

	for _, line := range lines(item.text()) {
		name, rest, _ := strings.Cut(line, " ")
		found[name] = rest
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

// upgrades reads the document of dnf 5. It writes nothing at all when nothing waits.
func upgrades(text string) ([]upgrade, bool) {
	if strings.TrimSpace(text) == "" {
		return nil, true
	}

	var document struct {
		Upgrades []upgrade `json:"upgrades"`
	}

	err := json.Unmarshal([]byte(text), &document)

	return document.Upgrades, err == nil
}

// apk reads lines such as "busybox-1.38.0-r13 aarch64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.38.0-r9]".
func (r *reader) apk(said map[string]*item) *server.Updates {
	if !r.ready(said, managerApk, "times", "list") {
		return nil
	}

	repositories := countRepositories(said[managerApk])
	if repositories == 0 {
		r.unread(updatesTopic, noSources)

		return nil
	}

	found := &server.Updates{Manager: managerApk, Missing: []string{}, Waiting: []server.Update{}}

	for _, line := range lines(said["list"].text()) {
		if strings.HasPrefix(line, "WARNING:") || strings.HasPrefix(line, "ERROR:") {
			found.Missing = append(found.Missing, repositoryIn(line))

			continue
		}

		if update, valid := readApk(line); valid {
			found.Waiting = append(found.Waiting, update)
		}
	}

	// Lists of releases from before an upgrade stay behind. The ones in use are the newest, as many as there are repositories.
	stamps := slices.SortedFunc(maps.Values(times(said["times"])), func(a, b time.Time) int { return b.Compare(a) })
	for _, at := range stamps[:max(0, min(len(stamps), repositories-len(found.Missing)))] {
		found.ListedAt = oldest(found.ListedAt, at)
	}

	return r.withLists(found)
}

func countRepositories(item *item) int {
	count := 0

	for _, line := range lines(item.text()) {
		words := strings.Fields(line)
		if len(words) > 0 && !strings.HasPrefix(words[0], "#") {
			count++
		}
	}

	return count
}

// repositoryIn finds the address in a warning, or the folder.
func repositoryIn(line string) string {
	for word := range strings.FieldsSeq(line) {
		switch word = strings.TrimSuffix(word, ":"); {
		case strings.Contains(word, "://"):
			return hostIn(word)
		case strings.HasPrefix(word, "/"):
			return safe.Line(strings.TrimSuffix(word, "/APKINDEX.tar.gz"))
		}
	}

	return "of a repository"
}

func readApk(line string) (server.Update, bool) {
	front, old, valid := strings.Cut(line, " [upgradable from: ")

	words := strings.Fields(front)
	if !valid || len(words) == 0 {
		return server.Update{}, false
	}

	name, available := nameAndVersion(words[0])
	_, installed := nameAndVersion(strings.TrimSuffix(old, "]"))

	return server.Update{Name: safe.Line(name), Installed: safe.Line(installed), Available: safe.Line(available)}, true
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

// pacman reads lines such as "linux 6.12.1-1 -> 6.12.2-1". The command ends with 1 when nothing waits.
func (r *reader) pacman(said map[string]*item) *server.Updates {
	if item := said["list"]; item.is(codeNothing) && strings.TrimSpace(item.body) == "" {
		item.code = codeOK
	}

	if !r.ready(said, managerPacman, "times", "list") {
		return nil
	}

	found := &server.Updates{Manager: managerPacman, Missing: []string{}, Waiting: []server.Update{}}
	pacmanLists(said, found)

	for _, line := range lines(said["list"].text()) {
		words := strings.Fields(line)

		const name, installed, arrow, available = 0, 1, 2, 3
		if len(words) > available && words[arrow] == "->" {
			found.Waiting = append(found.Waiting, server.Update{
				Name: safe.Line(words[name]), Installed: safe.Line(words[installed]), Available: safe.Line(words[available]),
			})
		}
	}

	return r.withLists(found)
}

func pacmanLists(said map[string]*item, found *server.Updates) {
	stamps := times(said["times"])

	// The time of a list is that of its contents. Those of Arch itself change every few days, those of others may not.
	var official, others *time.Time

	for _, name := range lines(said[managerPacman].text()) {
		at, known := stamps[name+".db"]

		switch {
		case !known:
			one := repository{name: name}
			found.Missing = append(found.Missing, one.show())
		case name == "core" || name == "extra":
			official = oldest(official, at)
		default:
			others = oldest(others, at)
		}
	}

	found.ListedAt = cmp.Or(official, others)
}
