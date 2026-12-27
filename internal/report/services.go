package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/judge"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const noneSeen = "none seen"

func updates(updates *server.Updates, now time.Time) string {
	if updates == nil {
		return unknown
	}

	urgent := 0

	for _, one := range updates.Waiting {
		if one.Security {
			urgent++
		}
	}

	text := "none waiting"
	if len(updates.Waiting) > 0 {
		text = fmt.Sprintf("%d waiting", len(updates.Waiting))
	}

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
		parts[i] = fmt.Sprintf("%s until %s", judge.Name(one), one.Ends.Format(time.DateOnly))
		if one.Ends.Before(now) {
			parts[i] = fmt.Sprintf("%s ended %s", judge.Name(one), one.Ends.Format(time.DateOnly))
		}
	}

	return few(parts)
}

func jobs(one *server.Server) string {
	if one.Jobs == nil {
		return unknown
	}

	text := words.Count(len(one.Jobs), "scheduled job")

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

func containers(containers []server.Container, now time.Time) string {
	if containers == nil {
		return unknown
	}

	if len(containers) == 0 {
		return "none"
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

	return few(open) + "; only from itself " + few(local)
}

func users(users []server.User) string {
	if users == nil {
		return unknown
	}

	parts := make([]string, len(users))
	for i := range users {
		one := &users[i]
		parts[i] = one.Name + " (" + strings.Join(Access(one), ", ") + ")"
	}

	return few(parts)
}

// Access tells how a user gets in.
func Access(one *server.User) []string {
	var parts []string

	if one.Admin != "" && one.Admin != one.Name {
		parts = append(parts, one.Admin)
	}

	switch {
	case one.Keys == nil:
		parts = append(parts, "keys not known")
	case len(one.Keys) == 0:
		parts = append(parts, "no key")
	default:
		parts = append(parts, words.Count(len(one.Keys), "key"))
	}

	switch one.Password {
	case server.PasswordSet:
		parts = append(parts, "password")
	case server.PasswordNone:
		parts = append(parts, "empty password")
	default:
	}

	if one.Expired {
		parts = append(parts, "expired")
	}

	return parts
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

	if len(parts) > most {
		return strings.Join(parts[:most], ", ") + fmt.Sprintf(" and %d more", len(parts)-most)
	}

	return list(parts)
}
