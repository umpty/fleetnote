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

	if urgent := updates.Urgent(); urgent > 0 {
		v.addf(server.Notice, server.TopicUpdates, "%s for security %s", words.Count(urgent, "update"), wait(urgent))
	}

	if gaps := len(updates.Missing); gaps > 0 {
		v.addf(server.Notice, server.TopicUpdates, "%s missing, so more updates can be waiting", words.Count(gaps, "list")+" of packages "+are(gaps))
	}

	if at := updates.ListedAt; at != nil && v.now.Sub(*at) > listOld {
		v.addf(server.Notice, server.TopicUpdates, "its list of packages is %s old, so newer updates are not known", words.Length(v.now.Sub(*at)))
	}
}

func are(amount int) string {
	if amount == 1 {
		return "is"
	}

	return "are"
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
	text := strings.Join(reasons[:min(len(reasons), shown)], "; ")

	if left := len(reasons) - shown; left > 0 {
		text += " and " + words.Count(left, "other reason")
	}

	v.addf(server.Notice, server.TopicRestart, "a restart is needed: %s", text)
}

func (v *verdict) certificates(certificates []*server.Certificate) {
	if v.now.IsZero() {
		return
	}

	for _, one := range certificates {
		left := one.Ends.Sub(v.now)
		level := server.Notice

		var text string

		switch {
		case left < 0:
			level, text = ended(one, words.Length(left))
		case one.Starts.After(v.now):
			level, text = server.Fault, "only starts in "+words.Length(one.Starts.Sub(v.now))
		case left < warning(one):
			text = "ends in " + words.Length(left)
		default:
			continue
		}

		v.addf(level, server.TopicCertificates, "%s %s (%s)", one.Name(), text, seen(one.Seen))
	}
}

func seen(places []string) string {
	const shown = 3

	if left := len(places) - shown; left > 0 {
		return strings.Join(places[:shown], ", ") + " and " + words.Count(left, "other place")
	}

	return strings.Join(places, ", ")
}

// ended tells how bad it is. Only a port that shows the certificate proves that somebody meets it.
func ended(one *server.Certificate, length string) (level server.Level, text string) {
	text = "ended " + length + " ago"

	switch {
	case !one.InUse:
		return server.Notice, text + ", and nothing was seen to use it"
	case !one.Shown():
		return server.Notice, text + ", and a setting names it"
	default:
		return server.Fault, text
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
	for i := range containers {
		one := &containers[i]
		name := one.FullName()

		switch {
		case one.State == "restarting" || one.State == "dead":
			v.addf(server.Fault, server.TopicContainers, "%s is %s", name, one.State)
		case one.State == "running" && one.Health == "unhealthy":
			v.addf(server.Fault, server.TopicContainers, "%s is unhealthy", name)
		case one.State == "running" && one.Built != nil && v.now.Sub(*one.Built) > imageOld:
			v.addf(server.Notice, server.TopicContainers, "%s runs an image of %s old (%s)", name, words.Length(v.now.Sub(*one.Built)), one.Image)
		default:
		}
	}
}

func (v *verdict) users(users []server.User) {
	for i := range users {
		one := &users[i]
		if one.Password != server.PasswordNone {
			continue
		}

		if one.SSHPassword != nil && *one.SSHPassword {
			v.addf(server.Fault, server.TopicUsers, "%s gets in over SSH with an empty password", one.Name)
		} else {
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
