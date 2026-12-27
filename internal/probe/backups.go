package probe

import (
	"regexp"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

func (r *reader) backups() {
	section := r.answer.get("backups")
	if section == nil {
		return
	}

	found := r.backupServices()

	for _, item := range section.items[1:] {
		path, isPath := strings.CutPrefix(item.name, "path ")
		if !isPath {
			continue
		}

		backup, why := files(item.body)
		backup.Name = safe.Line(path)

		if why != "" {
			r.unread("backup "+backup.Name, why)
		}

		found = append(found, backup)
	}

	r.server.Backups = found
}

// backupServices finds the timers that are named after a backup. The one of Debian that copies the list of packages is not one.
func (r *reader) backupServices() []server.Backup {
	tools := regexp.MustCompile(`backup|restic|borg|kopia|duplicity|duply|rsnapshot|btrbk|sanoid|syncoid|pgbackrest|barman|tarsnap|rustic`)
	found := []server.Backup{}

	services := map[string]map[string]string{}
	for _, block := range blocks(r.answer.get("jobs").item("services")) {
		services[block["Id"]] = block
	}

	for _, block := range blocks(r.answer.get("jobs").item("timers")) {
		if !tools.MatchString(block["Id"]) || block["Id"] == "dpkg-db-backup.timer" || block["ActiveState"] != "active" {
			continue
		}

		service := services[block["Triggers"]]
		backup := server.Backup{Name: safe.Line(block["Id"])}
		ended := stamp(service["ExecMainExitTimestamp"])

		switch {
		case service["Result"] != "success" && service["Result"] != "":
			backup.Failed = true
			backup.Note = "the last run failed"
		case ended != nil:
			backup.Last = ended
		default:
			backup.Note = "it has not run since the start"
		}

		found = append(found, backup)
	}

	return found
}

// files reads the time and size of the newest file, how many there are, and whether all of them were seen.
func files(text string) (backup server.Backup, why string) {
	rows := lines(text)
	if len(rows) == 0 {
		return backup, "it gave no answer in time"
	}

	switch rows[0] {
	case "missing":
		return server.Backup{Failed: true, Note: "there is nothing at this path"}, ""
	case closed:
		return backup, needsRoot
	default:
	}

	if rows[len(rows)-1] == closed {
		why = "a part of it needs root or took too long"
	}

	words := strings.Fields(rows[0])

	const fields = 2
	if len(words) != fields {
		if why == "" {
			backup.Failed = true
			backup.Note = "there is no file in it"
		}

		return backup, why
	}

	backup.Last = newest(rows[:1])

	if words[1] == "0" {
		backup.Failed = true
		backup.Note = "the newest file is empty"
	}

	return backup, why
}
