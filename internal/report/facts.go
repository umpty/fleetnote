package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// Fact is one line about a server.
type Fact struct {
	Topic server.Topic
	Text  string
}

const (
	unknown = "not known"
	// These are more than anybody reads. What stands behind them is counted.
	mostLines  = 100
	mostUnread = 20
	changed    = "changed"
)

// Headline tells what a server is.
func Headline(one *server.Server) string {
	parts := []string{one.System.Name, one.System.Architecture}

	if one.System.Container != "" {
		parts = append(parts, one.System.Container+" container")
	}

	if clock := one.Clock; clock != nil && clock.BootedAt != nil && one.System.Container == "" {
		parts = append(parts, "up "+words.Length(clock.Server.Sub(*clock.BootedAt)))
	}

	who := "as " + one.Login.User
	if !one.Login.Root {
		who += ", without root"
	}

	return strings.Join(append(parts, who), ", ")
}

// Facts returns what is known about a server, one line for each topic.
func Facts(one *server.Server) []Fact {
	now := time.Time{}
	if one.Clock != nil {
		now = one.Clock.Here
	}

	return []Fact{
		{server.TopicSupport, support(one.System)},
		{server.TopicUpdates, updates(one.Updates, now)},
		{server.TopicRestart, restart(one.Restart)},
		{server.TopicCertificates, certificates(one.Certificates, now)},
		{server.TopicJobs, jobs(one)},
		{server.TopicDisk, disks(one.Disks)},
		{server.TopicMemory, memory(one.Memory)},
		{server.TopicContainers, containers(one, now)},
		{server.TopicPorts, ports(one.Ports)},
		{server.TopicUsers, users(one)},
		{server.TopicBackup, backups(one.Backups, now)},
	}
}

func support(system *server.System) string {
	switch {
	case system.Rolling:
		return "rolling, for as long as it is updated"
	case system.SupportEnds == nil:
		return unknown
	case system.ExtendedEnds != nil:
		return fmt.Sprintf("until %s, with Ubuntu Pro until %s", system.SupportEnds, system.ExtendedEnds)
	case system.Support != "":
		return fmt.Sprintf("until %s, %s", system.SupportEnds, system.Support)
	default:
		return "until " + system.SupportEnds.String()
	}
}

func disks(disks []server.Disk) string {
	if disks == nil {
		return unknown
	}

	parts := make([]string, len(disks))
	for i, disk := range disks {
		parts[i] = fmt.Sprintf("%s %d%% of %s", disk.Mount, disk.Percent(), words.Size(disk.Size))
	}

	return few(parts)
}

func memory(memory *server.Memory) string {
	if memory == nil {
		return unknown
	}

	text := fmt.Sprintf("%s of %s left", words.Size(memory.Available), words.Size(memory.Total))
	if memory.SwapTotal > 0 {
		text += fmt.Sprintf(", swap %s of %s left", words.Size(memory.SwapAvailable), words.Size(memory.SwapTotal))
	}

	return text
}

func list(parts []string) string {
	if len(parts) == 0 {
		return "none"
	}

	return strings.Join(parts, ", ")
}

// Reason is why some things were not read.
type Reason struct {
	Why   string
	Whats []string
}

// Unread groups what was not read by the reason.
func Unread(one *server.Server) []Reason {
	var found []Reason

	places := map[string]int{}

	for _, unread := range one.Unread {
		at, known := places[unread.Why]
		if !known {
			at = len(found)
			places[unread.Why] = at
			found = append(found, Reason{Why: unread.Why})
		}

		found[at].Whats = append(found[at].Whats, unread.What)
	}

	return found
}

// String returns what was not read and why.
func (r Reason) String() string {
	return First(r.Whats, mostUnread) + ": " + r.Why
}

// Findings returns the first of many findings, and a line that counts the others.
func Findings(one *server.Server) []Line {
	found := make([]Line, 0, min(len(one.Findings), mostLines)+1)

	for i, finding := range one.Findings {
		if i == mostLines {
			return append(found, Line{Label: string(finding.Level), Text: "and " + words.Count(len(one.Findings)-mostLines, "other")})
		}

		found = append(found, Line{Label: string(finding.Level), Text: finding.Text})
	}

	return found
}

// Line is a text with a label in front of it.
type Line struct {
	Label string
	Text  string
}

// Changed returns what is different since the last time, and says with what it was compared.
func Changed(one *server.Server) []Line {
	if one.ComparedWith == nil {
		return nil
	}

	when := one.ComparedWith.Format("2006-01-02 15:04") + " UTC"

	if !one.Reached {
		return []Line{{Label: "last read", Text: when}}
	}

	if len(one.Changes) == 0 {
		return []Line{{Label: changed, Text: "nothing since " + when}}
	}

	found := make([]Line, 0, min(len(one.Changes), mostLines)+1)

	for i, change := range one.Changes {
		if i == mostLines {
			found = append(found, Line{Label: changed, Text: "and " + words.Count(len(one.Changes)-mostLines, "other thing")})

			break
		}

		found = append(found, Line{Label: changed, Text: change.Text})
	}

	return append(found, Line{Label: "since", Text: when})
}
