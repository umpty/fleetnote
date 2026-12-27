package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const noneSeen = "none seen"

func updates(updates *server.Updates, now time.Time) string {
	if updates == nil {
		return unknown
	}

	urgent := updates.Urgent()
	text := waiting(updates)

	switch {
	case !updates.SecurityKnown && len(updates.Waiting) > 0:
		text += ", " + updates.Manager + " does not tell which are for security"
	case urgent > 0:
		text += fmt.Sprintf(", %d for security", urgent)
	default:
	}

	if updates.ListedAt != nil {
		text += ", list of " + ago(*updates.ListedAt, now)
	}

	return text
}

func waiting(updates *server.Updates) string {
	switch count, gaps := len(updates.Waiting), len(updates.Missing); {
	case gaps > 0:
		return fmt.Sprintf("at least %d waiting, %s missing", count, words.Count(gaps, "list"))
	case count > 0:
		return fmt.Sprintf("%d waiting", count)
	default:
		return "none waiting"
	}
}

func ago(at, now time.Time) string {
	return words.Length(max(0, now.Sub(at))) + " ago"
}

func restart(restart *server.Restart) string {
	switch {
	case restart == nil:
		return unknown
	case restart.Needed:
		return "needed"
	default:
		return "not needed"
	}
}

func certificates(certificates []*server.Certificate, now time.Time) string {
	if certificates == nil {
		return unknown
	}

	if len(certificates) == 0 {
		return noneSeen
	}

	parts := make([]string, len(certificates))

	for i, one := range certificates {
		parts[i] = fmt.Sprintf("%s until %s", one.Name(), one.Ends.Format(time.DateOnly))
		if one.Ends.Before(now) {
			parts[i] = fmt.Sprintf("%s ended %s", one.Name(), one.Ends.Format(time.DateOnly))
		}
	}

	return few(parts)
}

func jobs(one *server.Server) string {
	if one.Jobs == nil {
		return unknown
	}

	text := words.Count(len(one.Jobs), "scheduled job")
	if one.Missed(server.TopicJobs) {
		text += " seen"
	}

	switch {
	case one.FailedUnits == nil:
		text += ", failed services not known"
	case len(one.FailedUnits) == 0:
		text += ", no failed service"
	default:
		text += ", " + words.Count(len(one.FailedUnits), "failed service")
	}

	return text
}

// noneOf says that there is nothing only when all of it was read.
func noneOf(one *server.Server, topic server.Topic) string {
	if one.Missed(topic) {
		return noneSeen
	}

	return "none"
}

func containers(one *server.Server, now time.Time) string {
	containers := one.Containers

	switch {
	case containers == nil:
		return unknown
	case len(containers) == 0:
		return noneOf(one, server.TopicContainers)
	}

	running := 0

	var oldest *server.Container

	for i := range containers {
		one := &containers[i]
		if one.State == "running" {
			running++
		}

		if one.Built != nil && (oldest == nil || one.Built.Before(*oldest.Built)) {
			oldest = one
		}
	}

	text := fmt.Sprintf("%d running, %d not", running, len(containers)-running)
	if oldest != nil {
		text += fmt.Sprintf(", oldest image %s of %s", oldest.Image, ago(*oldest.Built, now))
	}

	return text
}

func ports(ports []server.Port) string {
	if ports == nil {
		return unknown
	}

	var open, local []string

	for _, one := range ports {
		text := fmt.Sprintf("%d/%s", one.Port, one.Protocol)
		if one.Program != "" {
			text += " " + one.Program
		}

		if one.Open {
			open = append(open, text)
		} else {
			local = append(local, text)
		}
	}

	if len(local) == 0 {
		return few(open)
	}

	return few(open) + "; only local " + few(local)
}

func users(from *server.Server) string {
	if from.Users == nil {
		return unknown
	}

	parts := make([]string, len(from.Users))
	for i := range from.Users {
		one := &from.Users[i]
		parts[i] = one.Name + " (" + strings.Join(Access(one), ", ") + ")"
	}

	text := few(parts)
	if from.SSH != nil && len(from.SSH.Limits) > 0 {
		text += "; over SSH with " + few(from.SSH.Limits)
	}

	return text
}

// Access tells how a user gets in.
func Access(one *server.User) []string {
	var parts []string

	for _, way := range one.Admin {
		if way != one.Name {
			parts = append(parts, way)
		}
	}

	switch {
	case one.Keys == nil:
		parts = append(parts, "keys not known")
	case len(one.Keys) == 0:
		parts = append(parts, "no key")
	default:
		text := words.Count(len(one.Keys), "key")
		if one.SSHKey != nil && !*one.SSHKey {
			text += " that SSH does not take"
		}

		parts = append(parts, text)
	}

	if password := password(one); password != "" {
		parts = append(parts, password)
	}

	if one.Expired {
		parts = append(parts, "expired")
	}

	return parts
}

func password(one *server.User) string {
	text := map[string]string{server.PasswordSet: "password", server.PasswordNone: "empty password"}[one.Password]
	if text == "" || one.SSHPassword == nil {
		return text
	}

	return text + map[bool]string{true: " also over SSH", false: " not over SSH"}[*one.SSHPassword]
}

func backups(backups []server.Backup, now time.Time) string {
	if backups == nil {
		return unknown
	}

	if len(backups) == 0 {
		return noneSeen
	}

	parts := make([]string, len(backups))

	for i, one := range backups {
		parts[i] = one.Name + " " + one.Note
		if one.Last != nil {
			parts[i] = one.Name + " " + ago(*one.Last, now)
		}
	}

	return few(parts)
}

// few joins the first of many parts and counts the others.
func few(parts []string) string {
	const most = 12

	return First(parts, most)
}

// First joins the first of many parts and counts the others.
func First(parts []string, most int) string {
	if len(parts) > most {
		return strings.Join(parts[:most], ", ") + fmt.Sprintf(" and %d more", len(parts)-most)
	}

	return list(parts)
}
