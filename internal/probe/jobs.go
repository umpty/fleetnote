package probe

import (
	"cmp"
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
	scriptKind   = "script"
	timerKind    = "timer"
	noAnswer     = "systemd gave no answer"
	failedTopic  = "failed services"
	anacronTable = "/etc/anacrontab"
)

func (r *reader) jobs() {
	section := r.answer.get("jobs")
	if section == nil {
		return
	}

	r.services(section)

	r.server.Jobs = r.timers(section)

	for _, item := range section.items[1:] {
		r.server.Jobs = append(r.server.Jobs, r.jobsOf(item)...)
	}

	if len(r.server.Jobs) > mostRows {
		r.unread("some jobs", "there are too many")
		r.server.Jobs = r.server.Jobs[:mostRows]
	}
}

// services finds the failed ones, and leaves them unknown when nobody told that there are none.
func (r *reader) services(section *section) {
	switch firstLine(section.main().text()) {
	case "yes":
		names, details := section.find("failed"), section.find("failed units")

		switch {
		case names.fault() != "":
			r.unread(failedTopic, noAnswer)
		case strings.TrimSpace(names.text()) == "":
			r.server.FailedUnits = []server.Unit{}
		case details.fault() != "":
			r.server.FailedUnits = failedNames(r.rows(names, failedTopic))
		default:
			r.server.FailedUnits = failedUnits(details.text())
		}
	case "bus":
		r.unread(failedTopic, "the message bus is stopped, and a question would start it")
	default:
		openrc := section.find("openrc")

		switch {
		case openrc == nil:
			r.unread(failedTopic, "neither systemd nor OpenRC runs here")
		case r.whole(openrc, failedTopic):
			r.server.FailedUnits = failedNames(r.rows(openrc, failedTopic))
		}
	}
}

func (r *reader) jobsOf(item *item) []server.Job {
	kind, name, _ := strings.Cut(item.name, " ")

	switch kind {
	case "table":
		if r.whole(item, "crontab "+safe.Line(name)) {
			return r.crontab(item, "")
		}
	case "anacron":
		if r.whole(item, "crontab "+anacronTable) {
			return r.anacron(item)
		}
	case "user":
		if r.whole(item, "crontab of "+safe.Line(name)) {
			return r.crontab(item, name)
		}
	case "crontabs":
		r.unread("crontabs of other users", needsRoot)
	case "folder":
		r.whole(item, "scripts in "+safe.Line(name))
	case "script":
		return r.script(item, name)
	case "own":
		return r.own(item)
	}

	return nil
}

// own reads what crontab -l says to the user. Without a table it ends with an error and says so.
func (r *reader) own(item *item) []server.Job {
	if item.is(codeNothing) && (strings.Contains(item.body, "no crontab for") || strings.Contains(item.body, "can't open")) {
		return nil
	}

	if !r.whole(item, "crontab of "+r.server.Login.User) {
		return nil
	}

	return r.crontab(item, r.server.Login.User)
}

// script makes a job of a file in a folder such as /etc/cron.daily.
func (r *reader) script(item *item, path string) []server.Job {
	folder, name, _ := strings.CutLast(path, "/")
	when := folder[strings.LastIndexAny(folder, "/.")+1:]
	job := server.Job{Kind: scriptKind, Name: safe.Line(name), When: safe.Line(when), User: "root"}

	sum, _, _ := strings.Cut(item.text(), " ")
	if r.whole(item, "contents of "+safe.Line(path)) && sum != "" {
		job.Digest = r.digest(sum)
	}

	return []server.Job{job}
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

	return found[:min(len(found), mostRows)]
}

func failedNames(names []string) []server.Unit {
	units := make([]server.Unit, 0, len(names))
	for _, name := range names {
		units = append(units, server.Unit{Name: safe.Line(name)})
	}

	return units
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

func (r *reader) timers(section *section) []server.Job {
	jobs := []server.Job{}

	timers := section.find("timers")
	if timers == nil {
		if firstLine(section.main().text()) == "bus" {
			r.unread("timers", "the message bus is stopped, and a question would start it")
		}

		return jobs
	}

	if timers.fault() != "" {
		r.unread("timers", noAnswer)

		return jobs
	}

	services := section.find("services")
	results := map[string]map[string]string{}

	if services != nil && services.fault() != "" {
		r.unread("results of timers", noAnswer)
	} else {
		for _, block := range blocks(services.text()) {
			results[block["Id"]] = block
		}
	}

	for _, block := range blocks(timers.text()) {
		if block["ActiveState"] != "active" {
			continue
		}

		job := server.Job{Kind: timerKind, Name: safe.Line(block["Id"]), Last: stamp(block["LastTriggerUSec"])}
		job.Next = cmp.Or(stamp(block["NextElapseUSecRealtime"]), r.sinceStart(block["NextElapseUSecMonotonic"]))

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
	uptime, _, _ := strings.Cut(strings.TrimSpace(r.answer.get("clock").find("uptime").text()), " ")

	running, known := span(uptime + "s")
	if !valid || !known || length == 0 || r.server.Clock == nil {
		return nil
	}

	at := r.server.Clock.Server.Add(length - running).Truncate(time.Minute)

	return &at
}
