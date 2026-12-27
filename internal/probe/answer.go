package probe

import (
	"strconv"
	"strings"
)

// answer is the output of the script, cut into sections.
type answer struct {
	sections map[string]*section
	complete bool
}

type section struct {
	items []item
	notes []note
}

// item is a part of a section. The first one has no name.
type item struct {
	name string
	body string
}

// note names something that the script could not read, and the exit code of what tried.
type note struct {
	topic string
	code  string
}

const lastSection = "end"

// split cuts the output at the lines that start with the mark. What comes before the first section is
// noise from the shell of the login, and a last section without an end behind it was cut off.
func split(output, mark string) answer {
	parsed := answer{sections: map[string]*section{}}
	parts := strings.Split("\n"+output, "\n"+mark)

	var current *section

	var currentName string

	for _, part := range parts[1:] {
		head, body, _ := strings.Cut(part, "\n")
		if head == "" {
			continue
		}

		kind, rest := head[0], strings.TrimPrefix(head[1:], " ")

		switch {
		case kind == '=':
			currentName = rest
			current = &section{items: []item{{body: body}}}
			parsed.sections[rest] = current
		case current == nil:
		case kind == '>':
			current.items = append(current.items, item{name: rest, body: body})
		case kind == '!':
			topic, code, _ := strings.Cut(rest, " ")
			current.notes = append(current.notes, note{topic: topic, code: code})
			current.items[len(current.items)-1].body += "\n" + body
		}
	}

	if currentName == lastSection {
		parsed.complete = true
	} else {
		delete(parsed.sections, currentName)
	}

	delete(parsed.sections, lastSection)

	return parsed
}

// get returns a section, or nil when it is not in the answer.
func (a answer) get(name string) *section {
	return a.sections[name]
}

// main returns the text of the section before its first item.
func (s *section) main() string {
	if s == nil {
		return ""
	}

	return s.items[0].body
}

// item returns the text of the first item with this name.
func (s *section) item(name string) string {
	if s == nil {
		return ""
	}

	for _, item := range s.items[1:] {
		if item.name == name {
			return item.body
		}
	}

	return ""
}

func lines(text string) []string {
	var found []string

	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			found = append(found, line)
		}
	}

	return found
}

func firstLine(text string) string {
	for _, line := range lines(text) {
		return line
	}

	return ""
}

func number(text string) (uint64, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(text), 10, 64)

	return value, err == nil
}
