package page

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

func topics() []server.Topic {
	return []server.Topic{
		server.TopicSupport, server.TopicUpdates, server.TopicRestart, server.TopicCertificates, server.TopicJobs,
		server.TopicDisk, server.TopicMemory, server.TopicContainers, server.TopicPorts, server.TopicUsers, server.TopicBackup,
	}
}

const (
	unknown   = "unknown"
	none      = "none"
	noneSeen  = "none seen"
	mostNames = 100
)

// summarize puts a topic in a few characters.
func summarize(one *server.Server, topic server.Topic) cell {
	short := cell{Topic: topic, Text: brief(one, topic)}

	if short.Text == "" {
		short.Text = unknown
		short.Class = unknown
	}

	for _, level := range []server.Level{server.Notice, server.Fault} {
		if slices.ContainsFunc(one.Findings, func(finding server.Finding) bool { return finding.Topic == topic && finding.Level == level }) {
			short.Class = string(level)
			short.Spoken = string(level)
		}
	}

	return short
}

// brief returns nothing for what is not known.
func brief(one *server.Server, topic server.Topic) string {
	now := time.Time{}
	if one.Clock != nil {
		now = one.Clock.Here
	}

	return map[server.Topic]string{
		server.TopicSupport:      support(one.System),
		server.TopicUpdates:      updates(one.Updates),
		server.TopicRestart:      restart(one.Restart),
		server.TopicCertificates: certificates(one.Certificates, now),
		server.TopicJobs:         jobs(one),
		server.TopicDisk:         disks(one.Disks),
		server.TopicMemory:       memory(one.Memory),
		server.TopicContainers:   containers(one),
		server.TopicPorts:        ports(one.Ports),
		server.TopicUsers:        users(one.Users),
		server.TopicBackup:       backups(one.Backups, now),
		server.TopicClock:        "",
	}[topic]
}

func support(system *server.System) string {
	switch {
	case system.Rolling:
		return "rolling"
	case system.ExtendedEnds != nil:
		return system.ExtendedEnds.String()
	case system.SupportEnds != nil:
		return system.SupportEnds.String()
	default:
		return ""
	}
}

func updates(updates *server.Updates) string {
	switch {
	case updates == nil:
		return ""
	case len(updates.Missing) > 0 && len(updates.Waiting) == 0:
		return ""
	case len(updates.Missing) > 0:
		return strconv.Itoa(len(updates.Waiting)) + "+"
	case len(updates.Waiting) == 0:
		return none
	default:
		return strconv.Itoa(len(updates.Waiting))
	}
}

func restart(restart *server.Restart) string {
	switch {
	case restart == nil:
		return ""
	case restart.Needed:
		return "needed"
	default:
		return "no"
	}
}

func certificates(certificates []*server.Certificate, now time.Time) string {
	if certificates == nil || now.IsZero() {
		return ""
	}

	at := slices.IndexFunc(certificates, func(one *server.Certificate) bool { return one.InUse })
	if at < 0 {
		return noneSeen
	}

	// They are in the order of their end.
	if left := certificates[at].Ends.Sub(now); left > 0 {
		return words.Length(left)
	}

	return "ended"
}

func jobs(one *server.Server) string {
	switch {
	case one.Jobs == nil:
		return ""
	case len(one.FailedUnits) > 0:
		return fmt.Sprintf("%d failed", len(one.FailedUnits))
	case len(one.Jobs) == 0 && one.Missed(server.TopicJobs):
		return noneSeen
	case one.Missed(server.TopicJobs):
		return strconv.Itoa(len(one.Jobs)) + "+"
	default:
		return strconv.Itoa(len(one.Jobs))
	}
}

func disks(disks []server.Disk) string {
	if disks == nil {
		return ""
	}

	fullest := 0

	for i := range disks {
		if !disks[i].ReadOnly {
			fullest = max(fullest, disks[i].Percent())
		}
	}

	return fmt.Sprintf("%d%%", fullest)
}

func memory(memory *server.Memory) string {
	if memory == nil {
		return ""
	}

	return fmt.Sprintf("%d%%", words.Percent(memory.Total-min(memory.Available, memory.Total), memory.Total))
}

func containers(one *server.Server) string {
	switch containers := one.Containers; {
	case containers == nil:
		return ""
	case len(containers) == 0 && one.Missed(server.TopicContainers):
		return noneSeen
	case len(containers) == 0:
		return none
	default:
		running := 0

		for _, one := range containers {
			if one.State == "running" {
				running++
			}
		}

		return fmt.Sprintf("%d of %d", running, len(containers))
	}
}

func ports(ports []server.Port) string {
	if ports == nil {
		return ""
	}

	open := 0

	for i := range ports {
		if ports[i].Open {
			open++
		}
	}

	return fmt.Sprintf("%d open", open)
}

func users(users []server.User) string {
	if users == nil {
		return ""
	}

	return strconv.Itoa(len(users))
}

func backups(backups []server.Backup, now time.Time) string {
	switch {
	case backups == nil || now.IsZero():
		return ""
	case len(backups) == 0:
		return noneSeen
	}

	var oldest *time.Time

	for _, one := range backups {
		if one.Failed {
			return "failed"
		}

		if one.Last != nil && (oldest == nil || one.Last.Before(*oldest)) {
			oldest = one.Last
		}
	}

	if oldest == nil {
		return ""
	}

	return words.Length(max(0, now.Sub(*oldest)))
}

// table returns every detail of a topic.
//
//nolint:exhaustive // the other topics say all in one line
func table(one *server.Server, topic server.Topic) (heads []string, rows [][]entry) {
	switch topic {
	case server.TopicUpdates:
		return updateTable(one.Updates)
	case server.TopicRestart:
		return restartTable(one.Restart)
	case server.TopicCertificates:
		return certificateTable(one.Certificates)
	case server.TopicJobs:
		return jobTable(one)
	case server.TopicDisk:
		return diskTable(one.Disks)
	case server.TopicContainers:
		return containerTable(one.Containers)
	case server.TopicPorts:
		return portTable(one.Ports)
	case server.TopicUsers:
		return userTable(one.Users)
	default:
		return nil, nil
	}
}

func line(texts ...string) []entry {
	entries := make([]entry, len(texts))
	for i, text := range texts {
		entries[i] = entry{Text: text}
	}

	return entries
}

func updateTable(updates *server.Updates) (heads []string, rows [][]entry) {
	if updates == nil {
		return nil, nil
	}

	for _, one := range updates.Waiting {
		purpose := ""
		if one.Security {
			purpose = "security"
		}

		rows = append(rows, line(one.Name, one.Installed, one.Available, purpose))
	}

	return []string{"package", "installed", "available", "for"}, rows
}

func restartTable(restart *server.Restart) (heads []string, rows [][]entry) {
	if restart == nil {
		return nil, nil
	}

	for _, reason := range restart.Reasons {
		rows = append(rows, line(reason))
	}

	return []string{"reason"}, rows
}

func certificateTable(certificates []*server.Certificate) (heads []string, rows [][]entry) {
	for _, one := range certificates {
		issuer := one.Issuer
		if one.SelfSigned {
			issuer = "itself"
		}

		rows = append(rows, append(
			line(report.First(one.Names, mostNames), one.Starts.Format(time.DateOnly), one.Ends.Format(time.DateOnly), issuer, report.First(one.Seen, mostNames)),
			entry{Text: one.Fingerprint, Code: true},
		))
	}

	return []string{"names", "starts", "ends", "signed by", "seen in", "SHA-256"}, rows
}

func jobTable(one *server.Server) (heads []string, rows [][]entry) {
	for _, unit := range one.FailedUnits {
		rows = append(rows, line(strings.TrimSpace(unit.Name+" "+unit.Description), "failed service", "", date(unit.Since), "", unit.Result))
	}

	for _, job := range one.Jobs {
		rows = append(rows, line(job.Name, job.Kind, strings.TrimSpace(job.When+" "+job.User), date(job.Last), date(job.Next), job.Result))
	}

	return []string{"job", "kind", "when", "last", "next", "result"}, rows
}

func diskTable(disks []server.Disk) (heads []string, rows [][]entry) {
	for i := range disks {
		one := &disks[i]

		kind := one.Kind
		if one.ReadOnly {
			kind += ", read only"
		}

		rows = append(rows, line(one.Mount, one.Device, kind, words.Size(one.Size), words.Size(one.Available),
			fmt.Sprintf("%d%%", one.Percent()), fmt.Sprintf("%d%%", words.Percent(one.Files-one.FilesFree, one.Files))))
	}

	return []string{"path", "device", "kind", "size", "left", "used", "files used"}, rows
}

func containerTable(containers []server.Container) (heads []string, rows [][]entry) {
	for i := range containers {
		one := &containers[i]
		rows = append(rows, line(one.FullName(), one.Image, strings.TrimSpace(one.State+" "+one.Health), date(one.Started), date(one.Built), one.Engine))
	}

	return []string{"name", "image", "state", "started", "image made", "engine"}, rows
}

func portTable(ports []server.Port) (heads []string, rows [][]entry) {
	for i := range ports {
		one := &ports[i]
		rows = append(rows, line(fmt.Sprintf("%d/%s", one.Port, one.Protocol), report.First(one.Addresses, mostNames), one.Program, one.User))
	}

	return []string{"port", "address", "program", "user"}, rows
}

func userTable(users []server.User) (heads []string, rows [][]entry) {
	for i := range users {
		one := &users[i]
		rows = append(rows, line(one.Name, one.Shell, strings.Join(report.Access(one), ", "), "", ""))

		for _, key := range one.Keys {
			kind := key.Kind
			if key.Limited {
				kind += ", with limits"
			}

			rows = append(rows, append(line("", "", kind, key.Comment), entry{Text: key.Fingerprint, Code: true}))
		}
	}

	return []string{"user", "shell", "gets in with", "comment", "fingerprint"}, rows
}
