package report

import (
	"fmt"
	"strings"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// Fact is one line about a server.
type Fact struct {
	Topic server.Topic
	Text  string
}

const unknown = "not known"

// Headline tells what a server is.
func Headline(one *server.Server) string {
	parts := []string{one.System.Name, one.System.Architecture}

	if one.System.Container != "" {
		parts = append(parts, "a "+one.System.Container+" container")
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
	return []Fact{
		{server.TopicSupport, support(one.System)},
		{server.TopicDisk, disks(one.Disks)},
		{server.TopicMemory, memory(one.Memory)},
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
		parts[i] = fmt.Sprintf("%s %d%% of %s", disk.Mount, words.Percent(disk.Used, disk.Used+disk.Available), words.Size(disk.Size))
	}

	return list(parts)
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
