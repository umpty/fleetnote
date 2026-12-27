package probe

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const (
	dockerTopic   = "containers of docker"
	rootUser      = "root"
	stateRunning  = "running"
	stateStopped  = "stopped"
	engineDocker  = "docker"
	enginePodman  = "podman"
	noSenseReason = "it makes no sense"
)

// containers stay unknown when an engine that is there did not answer, because an empty list would say too much.
func (r *reader) containers() {
	section := r.answer.get("containers")
	accounts := r.answer.get("users")

	if section == nil || accounts == nil {
		return
	}

	for _, item := range section.items[1:] {
		if space, isSpace := strings.CutPrefix(item.name, "containerd "); isSpace {
			r.unread("containers of containerd in "+safe.Line(space), "only those of docker and podman are read")
		}
	}

	found, whole := r.dockers(section)

	more, valid := r.podmans(section, accounts)
	found = append(found, more...)
	whole = whole && valid

	if !r.server.Login.Root {
		r.unread("containers of podman of other users", needsRoot)
	}

	if len(found) > mostRows {
		r.unread("some containers", "there are too many")
		found = found[:mostRows]
	}

	if whole || len(found) > 0 {
		r.server.Containers = found
	}
}

// podmans returns the containers of podman of every user, and whether these can be all.
func (r *reader) podmans(sections ...*section) (found []server.Container, whole bool) {
	monitors := monitors(sections[0].find("conmon").text())
	whole = true

	seen := map[string]bool{}

	for _, section := range sections {
		for _, item := range section.items[1:] {
			if kind, _, _ := strings.Cut(item.name, " "); kind == enginePodman || kind == "volatile" {
				containers, valid := r.podman(item, monitors, seen)
				found = append(found, containers...)
				whole = whole && valid
			}
		}
	}

	return found, r.strangers(monitors, seen) && whole
}

// strangers names the containers that run, and that no file told about. It returns whether there are none.
func (r *reader) strangers(monitors map[string]monitor, seen map[string]bool) bool {
	owners := r.names()
	left := map[string]int{}

	for id, one := range monitors {
		owner := cmp.Or(owners[one.user], one.user)

		// Those of others are named by itself when the login is not root.
		if !seen[id] && (r.server.Login.Root || owner == r.server.Login.User) {
			left[owner]++
		}
	}

	for _, owner := range slices.Sorted(maps.Keys(left)) {
		r.unread(words.Count(left[owner], "running container")+" of podman of "+safe.Line(owner), "none of its files that are looked at tells about it")
	}

	return len(left) == 0
}

// dockers returns the containers of docker, and whether these can be all.
func (r *reader) dockers(section *section) (found []server.Container, whole bool) {
	found = []server.Container{}
	whole = true

	for _, item := range section.items[1:] {
		if !strings.HasPrefix(item.name, engineDocker) || item.name == "docker images" {
			continue
		}

		if why := closedDocker(item); why != "" {
			r.unread(dockerTopic, why)

			whole = whole && item.name == "docker rootless"
		} else {
			found = append(found, r.docker(item, section.find("docker images"))...)
		}
	}

	return found, whole
}

// closedDocker returns why docker was not asked, and nothing when it answered.
func closedDocker(item *item) string {
	switch item.name {
	case "docker rootless":
		return "some of it runs without root, for one user only"
	case "docker stopped":
		return "its service does not run, and a question could start it"
	case "docker closed":
		return "it needs root or the group docker"
	case "docker missing":
		return "the server has no docker command that leaves nothing behind"
	default:
		if item.fault() != "" {
			return "it gave no answer"
		}

		return ""
	}
}

func (r *reader) docker(containers, images *item) []server.Container {
	built := map[string]*time.Time{}

	if images != nil && r.whole(images, "age of the images of docker") {
		for _, line := range lines(images.text()) {
			id, date, _ := strings.Cut(line, "|")
			built[id] = iso(date)
		}
	}

	var found []server.Container

	for _, line := range r.rows(containers, dockerTopic) {
		const name, image, id, state, started, health, count = 0, 1, 2, 3, 4, 5, 6

		fields := strings.Split(line, "|")
		if len(fields) != count {
			continue
		}

		found = append(found, server.Container{
			Engine:  engineDocker,
			Owner:   rootUser,
			Name:    safe.Line(strings.TrimPrefix(fields[name], "/")),
			Image:   safe.Line(fields[image]),
			State:   safe.Line(fields[state]),
			Health:  safe.Line(fields[health]),
			Built:   built[fields[id]],
			Started: iso(fields[started]),
		})
	}

	return found
}

// monitor is a conmon, the process beside each running container of podman.
type monitor struct {
	user  string
	ticks uint64
}

func monitors(text string) map[string]monitor {
	found := map[string]monitor{}

	for _, line := range lines(text) {
		fields := strings.Fields(line)

		const user, ticks, id, count = 0, 1, 2, 3
		if len(fields) < count {
			continue
		}

		// One whose command does not tell the container still runs one.
		if fields[id] == "-" {
			fields[id] += line
		}

		if value, valid := number64(fields[ticks]); valid {
			found[fields[id]] = monitor{user: fields[user], ticks: value}
		}
	}

	return found
}

// stored is a container in the storage of podman. The text in Metadata is a document of its own.
type stored struct {
	ID       string   `json:"id"`
	Names    []string `json:"names"`
	Image    string   `json:"image"`
	Metadata string   `json:"metadata"`
}

type metadata struct {
	Image string `json:"image-name"`
	Name  string `json:"name"`
}

// podman reads the containers of one user from the files of the storage. Without a file there are none.
func (r *reader) podman(item *item, monitors map[string]monitor, seen map[string]bool) (found []server.Container, valid bool) {
	_, place, _ := strings.Cut(item.name, " ")
	owner, _, _ := strings.Cut(place, " ")

	if item.is(codeAbsent) {
		return nil, true
	}

	what := "containers of podman of " + safe.Line(owner)
	if !r.whole(item, what) {
		return nil, false
	}

	var containers []stored
	if err := json.Unmarshal([]byte(item.body), &containers); err != nil {
		r.unread(what, noSenseReason)

		return nil, false
	}

	built := r.podmanImages(place, owner)

	for _, one := range containers {
		if seen[one.ID] {
			continue
		}

		var about metadata

		// Other programs keep containers in the same storage, without a name that podman gave them.
		if json.Unmarshal([]byte(one.Metadata), &about) != nil || about.Name == "" {
			continue
		}

		seen[one.ID] = true

		found = append(found, r.podmanContainer(&one, &about, monitors, built, place))
	}

	return found, true
}

func (r *reader) podmanContainer(
	one *stored, about *metadata, monitors map[string]monitor, built map[string]*time.Time, place string,
) server.Container {
	owner, folder, _ := strings.Cut(place, " ")

	if _, known := built[one.Image]; !known && one.Image != "" {
		r.unread("age of the image of "+safe.Line(about.Name), "it lies in another storage")
	}

	container := server.Container{
		Engine: enginePodman, Owner: safe.Line(owner), Name: safe.Line(about.Name), Image: safe.Line(about.Image),
		State: stateStopped, Built: built[one.Image],
	}

	if beside, runs := monitors[one.ID]; runs && r.isOf(beside, owner) {
		container.State = stateRunning
		container.Started = r.startOf(beside)
		container.Health = r.health(path.Join(folder, one.ID))
	}

	return container
}

// isOf reports whether a monitor belongs to the owner of the storage, so that nobody can make another container look alive.
func (r *reader) isOf(monitor monitor, owner string) bool {
	if owner == rootUser {
		return monitor.user == "0"
	}

	return r.ids()[owner] == monitor.user
}

func (r *reader) startOf(monitor monitor) *time.Time {
	const perSecond = 100

	if r.server.Clock == nil || r.server.Clock.BootedAt == nil {
		return nil
	}

	at := moment(uint64(max(0, r.server.Clock.BootedAt.Unix())) + monitor.ticks/perSecond)

	return &at
}

func (r *reader) podmanImages(place, owner string) map[string]*time.Time {
	built := map[string]*time.Time{}

	for _, section := range []*section{r.answer.get("containers"), r.answer.get("users")} {
		item := section.find("images " + place)
		if item == nil || item.is(codeAbsent) {
			continue
		}

		var images []struct {
			ID      string `json:"id"`
			Created string `json:"created"`
		}

		if !r.whole(item, "age of the images of "+safe.Line(owner)) {
			continue
		}

		if err := json.Unmarshal([]byte(item.body), &images); err != nil {
			r.unread("age of the images of "+safe.Line(owner), noSenseReason)

			continue
		}

		for _, image := range images {
			built[image.ID] = iso(image.Created)
		}
	}

	return built
}

var plainState = regexp.MustCompile(`^[a-z]{1,20}$`)

// health reads the log of the checks, which holds what they decided last.
func (r *reader) health(container string) string {
	for _, section := range []*section{r.answer.get("containers"), r.answer.get("users")} {
		item := section.find("health " + container)
		if item == nil {
			continue
		}

		var log struct {
			Status string `json:"Status"`
		}

		if r.whole(item, "health of a container") && json.Unmarshal([]byte(item.body), &log) == nil {
			if !plainState.MatchString(log.Status) {
				return ""
			}

			return log.Status
		}
	}

	return ""
}
