package probe

import (
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

// closed is the note of the script about something that this user may not read.
const closed = "closed"

func (r *reader) containers() {
	section := r.answer.get("containers")
	if section == nil {
		return
	}

	for _, note := range section.notes {
		r.unread(containerNote(note))
	}

	asked := false
	found := []server.Container{}

	for _, item := range section.items[1:] {
		if !strings.Contains(item.name, " ") {
			asked = true
			found = append(found, ofEngine(item, section.item(item.name+" images"))...)
		}
	}

	if asked && !failed(section) || !asked && len(section.notes) == 0 {
		r.server.Containers = found
	}
}

func ofEngine(engine item, images string) []server.Container {
	built := map[string]*time.Time{}

	for _, line := range lines(images) {
		id, date, _ := strings.Cut(line, "|")
		built[id] = iso(date)
	}

	var found []server.Container

	for _, line := range lines(engine.body) {
		const name, image, id, state, started, health, count = 0, 1, 2, 3, 4, 5, 6

		fields := strings.Split(line, "|")
		if len(fields) != count {
			continue
		}

		found = append(found, server.Container{
			Engine:  engine.name,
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

// failed reports whether an engine did not answer, so that an empty list would say too much.
func failed(section *section) bool {
	for _, note := range section.notes {
		if note.code != "users" && note.code != closed {
			return true
		}
	}

	return false
}

func containerNote(note note) (what, why string) {
	switch {
	case note.topic == "docker" && note.code == closed:
		return "containers of docker", "it needs root or the group docker"
	case note.code == closed:
		return "containers of podman of other users", needsRoot
	case note.code == "users":
		return "containers of podman of other users", "it tells each user only about its own"
	case note.code == "client":
		return "containers of docker", "the server has no docker command"
	default:
		return "containers of " + safe.Line(note.topic), "it gave no answer"
	}
}
