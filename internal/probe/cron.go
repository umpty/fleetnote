package probe

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// crontab reads the lines of a table. The one of the system names a user on each line, that of a user does not.
func (r *reader) crontab(table *item, user string) []server.Job {
	var jobs []server.Job

	unclear := 0
	setting := regexp.MustCompile(`^["']?\w+["']?\s*=`)

	for _, line := range r.rows(table, "some lines of the "+safe.Line(table.name)) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || setting.MatchString(line) {
			continue
		}

		when, command, valid := cutTimes(line)

		owner := user
		if owner == "" {
			owner, command = cutWord(command)
			valid = valid && r.ids()[owner] != ""
		}

		valid = valid && command != ""

		// cron does not run such a line, and any word of it may be the one that nobody should see.
		if !valid {
			unclear++

			continue
		}

		if !runsFolder(command) {
			jobs = append(jobs, server.Job{
				Kind: cronKind, Name: program(command), When: safe.Line(when), User: safe.Line(owner), Digest: r.digest(command),
			})
		}
	}

	r.unclear(unclear, "the "+safe.Line(table.name))

	return jobs
}

// runsFolder reports whether a job only runs the scripts in a folder of the system. These are listed one by one.
func runsFolder(command string) bool {
	return regexp.MustCompile(`^(test -x /usr/sbin/anacron \|\| )?([({] ?)?(cd / && )?(nice )?run-parts (--report )?` +
		`/etc/(cron\.(hourly|daily|weekly|monthly)|periodic/(15min|hourly|daily|weekly|monthly));?( ?[)}])?$`).MatchString(command)
}

// anacron reads the table of jobs that run every so many days: DAYS DELAY NAME COMMAND.
func (r *reader) anacron(table *item) []server.Job {
	var jobs []server.Job

	unclear := 0
	setting := regexp.MustCompile(`^\w+\s*=`)
	period := regexp.MustCompile(`^(\d{1,4}|@(daily|weekly|monthly|yearly))$`)

	for _, line := range r.rows(table, "some lines of "+anacronTable) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || setting.MatchString(line) {
			continue
		}

		days, rest := cutWord(line)
		_, rest = cutWord(rest)
		_, command := cutWord(rest)

		if !period.MatchString(days) || command == "" {
			unclear++

			continue
		}

		if days[0] != '@' {
			days = "every " + days + " days"
		}

		if !runsFolder(command) {
			jobs = append(jobs, server.Job{Kind: cronKind, Name: program(command), When: days, User: rootUser, Digest: r.digest(command)})
		}
	}

	r.unclear(unclear, anacronTable)

	return jobs
}

func (r *reader) unclear(count int, table string) {
	if count > 0 {
		r.unread(words.Count(count, "line")+" of "+table, "they do not have the form of a job")
	}
}

// cutTimes cuts behind the five fields with times, or behind one such as @daily, and checks that they are times.
func cutTimes(line string) (when, rest string, valid bool) {
	const fields = 5

	if line[0] == '@' {
		when, rest = cutWord(line)
		names := []string{"reboot", "yearly", "annually", "monthly", "weekly", "daily", "midnight", "hourly", "every_minute"}

		return when, rest, slices.Contains(names, strings.ToLower(when[1:]))
	}

	// A dash in front keeps cronie from logging the job.
	times := make([]string, fields)
	rest = strings.TrimPrefix(line, "-")
	valid = true

	for i := range times {
		times[i], rest = cutWord(rest)
		valid = valid && isTime(times[i])
	}

	return strings.Join(times, " "), rest, valid
}

// isTime reports whether a field holds numbers, stars and names of months and days, and nothing else.
func isTime(field string) bool {
	const names = " jan feb mar apr may jun jul aug sep oct nov dec sun mon tue wed thu fri sat "

	numbers := regexp.MustCompile(`^(\*|[0-9]{1,2})$`)

	for part := range strings.FieldsFuncSeq(field, func(symbol rune) bool { return strings.ContainsRune(",-/~", symbol) }) {
		if !numbers.MatchString(part) && !strings.Contains(names, " "+strings.ToLower(part)+" ") {
			return false
		}
	}

	return field != ""
}

func cutWord(text string) (word, rest string) {
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}

	return text[:end], strings.TrimLeftFunc(text[end:], unicode.IsSpace)
}

const unnamed = "a command"

// program returns the first word of a command, and nothing of what follows it, because that may hold a password. It
// shows only a word that the shell takes as it stands. Whatever it is not sure about it does not show.
func program(command string) string {
	rest := strings.TrimLeft(command, " \t")

	for {
		word, behind, plain := shellWord(rest)

		switch {
		case !plain && !assignment(word):
			return unnamed
		case assignment(word):
			// A variable for the command stands in front of it.
			if behind == "" || behind[0] != ' ' && behind[0] != '\t' {
				return unnamed
			}

			rest = strings.TrimLeft(behind, " \t")
		case regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./+-]*$`).MatchString(word):
			return safe.Line(word)
		default:
			return unnamed
		}
	}
}

func assignment(word string) bool {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`).MatchString(word)
}

// shellWord cuts the first word the way a shell does. It is plain when no character in it means anything to the shell.
// Where a word cannot be followed to its end, such as behind $( or an open quote, nothing is left behind it.
func shellWord(text string) (word, rest string, plain bool) {
	plain = true

	for at := 0; at < len(text); at++ {
		switch symbol := text[at]; symbol {
		case ' ', '\t', ';', '&', '|', '<', '>', '(', ')':
			return text[:at], text[at:], plain
		case '\'', '"':
			plain = false

			end := closing(text, at)
			if end < 0 {
				return text, "", false
			}

			at = end
		case '\\':
			plain = false
			at++
		case '`', '%':
			return text, "", false
		case '$':
			plain = false

			if at+1 < len(text) && (text[at+1] == '(' || text[at+1] == '{') {
				return text, "", false
			}
		case '*', '?', '[', ']', '{', '}', '~', '!', '#', '^':
			plain = false
		}
	}

	return text, "", plain
}

// closing returns the place of the quote that closes the one at the start, or a negative number when the word goes on
// in a way that is not followed here.
func closing(text string, start int) int {
	for at := start + 1; at < len(text); at++ {
		switch {
		case text[at] == text[start]:
			return at
		case text[at] == '%':
			return -1
		case text[start] == '"' && text[at] == '\\':
			at++
		case text[start] == '"' && (text[at] == '`' || text[at] == '$' && at+1 < len(text) && text[at+1] == '('):
			return -1
		}
	}

	return -1
}
