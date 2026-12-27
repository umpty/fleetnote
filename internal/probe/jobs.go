package probe

import (
	"regexp"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

const (
	resultOK     = "ok"
	resultFailed = "failed"
	cronKind     = "cron"
)

func (r *reader) jobs() {
	section := r.answer.get("jobs")
	if section == nil {
		return
	}

	for _, note := range section.notes {
		r.unread(jobNote(note))
	}

	r.server.Jobs = []server.Job{}

	for _, item := range section.items[1:] {
		kind, name, _ := strings.Cut(item.name, " ")

		switch kind {
		case "failed":
			r.server.FailedUnits = failedUnits(item.body)
		case "openrc":
			r.server.FailedUnits = failedNames(item.body)
		default:
			r.server.Jobs = append(r.server.Jobs, r.jobsOf(kind, name, item.body)...)
		}
	}

	if r.server.FailedUnits == nil {
		r.unread("failed services", "neither systemd nor OpenRC runs here")
	}
}

func jobNote(note note) (what, why string) {
	switch note.topic {
	case "crontabs":
		return "crontabs of other users", needsRoot
	case "crontab":
		return "crontab " + safe.Line(note.code), needsRoot
	default:
		return "timers", "systemd gave no answer"
	}
}

func (r *reader) jobsOf(kind, name, body string) []server.Job {
	switch kind {
	case "timers":
		return r.timers(body, r.answer.get("jobs").item("services"))
	case "table":
		return crontab(body, "")
	case "user":
		return crontab(body, name)
	case "folder":
		var jobs []server.Job

		for _, script := range lines(body) {
			jobs = append(jobs, server.Job{Kind: cronKind, Name: safe.Line(script), When: safe.Line(name), User: "root"})
		}

		return jobs
	default:
		return nil
	}
}

func failedNames(text string) []server.Unit {
	names := lines(text)
	units := make([]server.Unit, 0, len(names))

	for _, name := range names {
		units = append(units, server.Unit{Name: safe.Line(name)})
	}

	return units
}

// blocks reads what systemctl show prints: lines of NAME=value, with an empty line between units.
func blocks(text string) []map[string]string {
	var found []map[string]string

	// Podman runs each health check as a unit named after the container. The container itself tells how it is.
	check := regexp.MustCompile(`^[0-9a-f]{64}(-[0-9a-f]+)?\.`)

	for part := range strings.SplitSeq(text, "\n\n") {
		block := map[string]string{}

		for _, line := range lines(part) {
			name, value, _ := strings.Cut(line, "=")
			block[name] = value
		}

		if block["Id"] != "" && !check.MatchString(block["Id"]) {
			found = append(found, block)
		}
	}

	return found
}

func failedUnits(text string) []server.Unit {
	found := blocks(text)
	units := make([]server.Unit, 0, len(found))

	for _, block := range found {
		unit := server.Unit{
			Name:   safe.Line(block["Id"]),
			Result: safe.Line(block["Result"]),
			Since:  stamp(block["StateChangeTimestamp"]),
		}
		if block["Description"] != block["Id"] {
			unit.Description = safe.Line(block["Description"])
		}

		units = append(units, unit)
	}

	return units
}

func (r *reader) timers(timers, services string) []server.Job {
	results := map[string]map[string]string{}
	for _, block := range blocks(services) {
		results[block["Id"]] = block
	}

	var jobs []server.Job

	for _, block := range blocks(timers) {
		if block["ActiveState"] != "active" {
			continue
		}

		job := server.Job{Kind: "timer", Name: safe.Line(block["Id"]), Last: stamp(block["LastTriggerUSec"])}

		job.Next = stamp(block["NextElapseUSecRealtime"])
		if job.Next == nil {
			job.Next = r.sinceStart(block["NextElapseUSecMonotonic"])
		}

		// Without a time of exit, the service has not run since the start, and success is only its first state.
		service := results[block["Triggers"]]
		if stamp(service["ExecMainExitTimestamp"]) != nil {
			job.Result = resultOK
		}

		if result := service["Result"]; result != "" && result != "success" {
			job.Result = resultFailed
		}

		jobs = append(jobs, job)
	}

	return jobs
}

// sinceStart turns a length of time after the start of the server into a time.
func (r *reader) sinceStart(text string) *time.Time {
	length, valid := span(text)
	uptime, _, _ := strings.Cut(r.answer.get("clock").item("uptime"), " ")

	running, known := span(uptime + "s")
	if !valid || !known || length == 0 || r.server.Clock == nil {
		return nil
	}

	at := r.server.Clock.Server.Add(length - running).Truncate(time.Minute)

	return &at
}
