package judge

import (
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

func (v *verdict) updates(updates *server.Updates) {
	if updates == nil {
		return
	}

	urgent := 0

	for _, one := range updates.Waiting {
		if one.Security {
			urgent++
		}
	}

	if urgent > 0 {
		v.addf(server.Notice, server.TopicUpdates, "%s for security %s", words.Count(urgent, "update"), wait(urgent))
	}

	if at := updates.ListedAt; at != nil && v.now.Sub(*at) > listOld {
		v.addf(server.Notice, server.TopicUpdates, "its list of packages is %s old, so newer updates are not known", words.Length(v.now.Sub(*at)))
	}
}

func wait(amount int) string {
	if amount == 1 {
		return "waits"
	}

	return "wait"
}

func (v *verdict) restart(restart *server.Restart) {
	if restart == nil || !restart.Needed {
		return
	}

	const shown = 2

	reasons := restart.Reasons
	text := strings.Join(reasons[:min(len(reasons), shown)], ", ")

	if left := len(reasons) - shown; left > 0 {
		text += " and " + words.Count(left, "other reason")
	}

	v.addf(server.Notice, server.TopicRestart, "a restart is needed: %s", text)
}

func (v *verdict) certificates(certificates []*server.Certificate) {
	for _, one := range certificates {
		if v.now.IsZero() {
			return
		}

		left := one.Ends.Sub(v.now)

		switch {
		case left < 0 && one.InUse && !one.Shown():
			v.addf(server.Notice, server.TopicCertificates, "%s ended %s ago, and a setting names it (%s)",
				one.Name(), words.Length(left), strings.Join(one.Seen, ", "))
		case left < 0 && one.InUse:
			v.addf(server.Fault, server.TopicCertificates, "%s ended %s ago (%s)", one.Name(), words.Length(left), strings.Join(one.Seen, ", "))
		case left < 0:
			v.addf(server.Notice, server.TopicCertificates, "%s ended %s ago, and nothing was seen to use it (%s)",
				one.Name(), words.Length(left), strings.Join(one.Seen, ", "))
		case one.Starts.After(v.now):
			v.addf(server.Fault, server.TopicCertificates, "%s only starts in %s (%s)",
				one.Name(), words.Length(one.Starts.Sub(v.now)), strings.Join(one.Seen, ", "))
		case left < warning(one):
			v.addf(server.Notice, server.TopicCertificates, "%s ends in %s (%s)", one.Name(), words.Length(left), strings.Join(one.Seen, ", "))
		default:
		}
	}
}

// warning is three weeks, and less for a certificate that lives shortly. Most programs renew after two thirds of the time.
func warning(one *server.Certificate) time.Duration {
	const (
		most  = 21 * words.Day
		share = 5
	)

	return min(most, one.Ends.Sub(one.Starts)/share)
}

func (v *verdict) jobs(units []server.Unit, jobs []server.Job) {
	known := map[string]bool{}

	for i, unit := range units {
		known[strings.TrimSuffix(unit.Name, ".service")] = true

		if i == mostUnits {
			v.addf(server.Fault, server.TopicJobs, "and %s more", words.Count(len(units)-mostUnits, "failed service"))
		}

		if i >= mostUnits {
			continue
		}

		text := unit.Name + " failed"
		if unit.Since != nil {
			text += " " + words.Length(v.now.Sub(*unit.Since)) + " ago"
		}

		v.addf(server.Fault, server.TopicJobs, "%s", text)
	}

	for _, job := range jobs {
		if job.Result == "failed" && !known[strings.TrimSuffix(job.Name, ".timer")] {
			v.addf(server.Fault, server.TopicJobs, "the last run of %s failed", job.Name)
		}
	}
}

func (v *verdict) containers(containers []server.Container) {
	for _, one := range containers {
		switch {
		case one.State == "restarting" || one.State == "dead":
			v.addf(server.Fault, server.TopicContainers, "%s is %s", one.Name, one.State)
		case one.State == "running" && one.Health == "unhealthy":
			v.addf(server.Fault, server.TopicContainers, "%s is unhealthy", one.Name)
		case one.State == "running" && one.Built != nil && v.now.Sub(*one.Built) > imageOld:
			v.addf(server.Notice, server.TopicContainers, "%s runs an image of %s old (%s)", one.Name, words.Length(v.now.Sub(*one.Built)), one.Image)
		default:
		}
	}
}

func (v *verdict) users(users []server.User) {
	for _, one := range users {
		if one.Password == server.PasswordNone {
			v.addf(server.Notice, server.TopicUsers, "%s has an empty password", one.Name)
		}
	}
}

func (v *verdict) backups(backups []server.Backup) {
	for _, one := range backups {
		switch {
		case one.Failed:
			v.addf(server.Fault, server.TopicBackup, "%s: %s", one.Name, one.Note)
		case one.Last != nil && v.now.Sub(*one.Last) > backupOld:
			v.addf(server.Notice, server.TopicBackup, "%s: the last one is %s old", one.Name, words.Length(v.now.Sub(*one.Last)))
		default:
		}
	}
}
