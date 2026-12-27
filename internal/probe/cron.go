package probe

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

// crontab reads the lines of a table. The one of the system names a user on each line, that of a user does not.
func crontab(text, user string) []server.Job {
	var jobs []server.Job

	setting := regexp.MustCompile(`^["']?\w+["']?\s*=`)

	for _, line := range lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || setting.MatchString(line) {
			continue
		}

		when, command := cutTimes(line)

		owner := user
		if owner == "" {
			owner, command = cutWord(command)
		}

		// The scripts in the folders of the system are listed one by one.
		if command == "" || strings.Contains(command, "run-parts") && strings.Contains(command, "/etc/") {
			continue
		}

		jobs = append(jobs, server.Job{
			Kind: cronKind, Name: safe.Line(programs(command)), When: safe.Line(when), User: safe.Line(owner),
		})
	}

	return jobs
}

// cutTimes cuts behind the five fields with times, or behind one such as @daily.
func cutTimes(line string) (when, rest string) {
	const fields = 5

	count := fields
	if line[0] == '@' {
		count = 1
	}

	words := make([]string, count)
	rest = line

	for i := range words {
		words[i], rest = cutWord(rest)
	}

	return strings.TrimSpace(strings.Join(words, " ")), rest
}

func cutWord(text string) (word, rest string) {
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}

	return text[:end], strings.TrimLeftFunc(text[end:], unicode.IsSpace)
}

const unnamed = "a command"

// programs names what a command starts, and nothing of its arguments, because those may hold a password.
// Whatever it is not sure about it does not show.
func programs(command string) string {
	parts, valid := commands(command)
	if !valid {
		return unnamed
	}

	assignment := regexp.MustCompile(`^\w+\+?=`)
	program := regexp.MustCompile(`^[\w./][\w./+-]*$`)
	glue := []string{"cd", "test", "true", "sleep", "exec", "if", "then", "else", "fi", "do", "done", "while", "umask", ".", "set", "export"}

	var names []string

	for _, words := range parts {
		for _, word := range words {
			if assignment.MatchString(word) {
				continue
			}

			if program.MatchString(word) && !slices.Contains(glue, word) && !slices.Contains(names, word) {
				names = append(names, word)
			}

			break
		}
	}

	if len(names) == 0 {
		return unnamed
	}

	return strings.Join(names, ", ")
}

// commands cuts a line of shell into its simple commands and their words. It gives up on what it cannot follow.
func commands(line string) (parts [][]string, valid bool) {
	// Behind a percent sign follows the input of the command.
	line = regexp.MustCompile(`(^|[^\\])%.*`).ReplaceAllString(line, "$1")
	if strings.Contains(line, "`") || strings.Contains(line, "$(") {
		return nil, false
	}

	// Quoted and escaped text becomes a word that no program is called by.
	line = regexp.MustCompile(`'[^']*'|"(\\.|[^"\\])*"|\\.`).ReplaceAllString(line, "\x00")
	if strings.ContainsAny(line, `'"\`) {
		return nil, false
	}

	line = regexp.MustCompile(`>&|&>`).ReplaceAllString(line, " > ")

	for part := range strings.FieldsFuncSeq(line, func(symbol rune) bool { return strings.ContainsRune(";|&(){}!", symbol) }) {
		parts = append(parts, strings.Fields(part))
	}

	return parts, true
}
