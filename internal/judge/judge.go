// Package judge decides what in a server asks for attention.
package judge

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const (
	diskFull       = 95
	diskNearlyFull = 85
	memoryScarce   = 95
	clockDrift     = 5 * time.Minute
	supportWarning = 90 * words.Day
	listOld        = 14 * words.Day
	backupOld      = 8 * words.Day
	imageOld       = 365 * words.Day
	mostUnits      = 10
)

// Findings returns what is wrong, and then what will be.
func Findings(from *server.Server) []server.Finding {
	verdict := &verdict{now: now(from), findings: []server.Finding{}}

	verdict.support(from.System)
	verdict.updates(from.Updates)
	verdict.restart(from.Restart)
	verdict.certificates(from.Certificates)
	verdict.jobs(from.FailedUnits, from.Jobs)
	verdict.disks(from.Disks)
	verdict.memory(from.Memory)
	verdict.containers(from.Containers)
	verdict.users(from.Users)
	verdict.backups(from.Backups)
	verdict.clock(from.Clock)

	slices.SortStableFunc(verdict.findings, func(a, b server.Finding) int { return cmp.Compare(rank(a), rank(b)) })

	return verdict.findings
}

func rank(finding server.Finding) int {
	if finding.Level == server.Fault {
		return 0
	}

	return 1
}

// now is the time here, because a clock that is wrong on the server would make an old certificate look good.
func now(from *server.Server) time.Time {
	if from.Clock == nil {
		return time.Time{}
	}

	return from.Clock.Here
}

type verdict struct {
	now      time.Time
	findings []server.Finding
}

func (v *verdict) addf(level server.Level, topic server.Topic, format string, values ...any) {
	v.findings = append(v.findings, server.Finding{Level: level, Topic: topic, Text: fmt.Sprintf(format, values...)})
}

func (v *verdict) support(system *server.System) {
	if system.SupportEnds == nil || v.now.IsZero() {
		return
	}

	ends := *system.SupportEnds
	if system.ExtendedEnds != nil {
		ends = *system.ExtendedEnds
	}

	left := ends.Until(v.now)

	switch {
	case left >= supportWarning:
	case left >= -words.Day:
		v.addf(server.Notice, server.TopicSupport, "support ends on %s", ends)
	case system.SupportSold:
		v.addf(server.Notice, server.TopicSupport, "support ended on %s, except %s", ends, system.Support)
	default:
		v.addf(server.Fault, server.TopicSupport, "support ended on %s", ends)
	}
}

func (v *verdict) disks(disks []server.Disk) {
	for _, disk := range disks {
		if disk.ReadOnly {
			continue
		}

		v.full(disk.Mount, "full", disk.Percent())
		v.full(disk.Mount, "of its files used", words.Percent(disk.Files-disk.FilesFree, disk.Files))
	}
}

func (v *verdict) full(mount, what string, percent int) {
	switch {
	case percent >= diskFull:
		v.addf(server.Fault, server.TopicDisk, "%s is %d%% %s", mount, percent, what)
	case percent >= diskNearlyFull:
		v.addf(server.Notice, server.TopicDisk, "%s is %d%% %s", mount, percent, what)
	default:
	}
}

func (v *verdict) memory(memory *server.Memory) {
	if memory == nil {
		return
	}

	if used := words.Percent(memory.Total-min(memory.Available, memory.Total), memory.Total); used >= memoryScarce {
		v.addf(server.Notice, server.TopicMemory, "%s of %s memory left", words.Size(memory.Available), words.Size(memory.Total))
	}
}

func (v *verdict) clock(clock *server.Clock) {
	if clock == nil {
		return
	}

	drift := clock.Server.Sub(clock.Here)

	switch {
	case drift > clockDrift:
		v.addf(server.Notice, server.TopicClock, "the clock is %s ahead", words.Length(drift))
	case drift < -clockDrift:
		v.addf(server.Notice, server.TopicClock, "the clock is %s behind", words.Length(drift))
	default:
	}
}
