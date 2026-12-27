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
	items []*item
	named map[string]*item
}

func newSection(body string) *section {
	return &section{items: []*item{{body: body}}, named: map[string]*item{}}
}

func (s *section) add(one *item) {
	s.items = append(s.items, one)
	if s.named[one.name] == nil {
		s.named[one.name] = one
	}
}

// item is a part of a section. The first one has no name. It ends with the exit code of what wrote it, and without
// one it broke off.
type item struct {
	name  string
	body  string
	code  int
	limit int
	ended bool
}

const (
	lastSection = "end"
	mostRows    = 20000
)

// split cuts the output at the lines that start with the mark. What comes before the first section is
// noise from the shell of the login, and a last section without another one behind it was cut off.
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
			current = newSection(body)
			parsed.sections[rest] = current
		case current == nil:
		case kind == '>':
			current.add(&item{name: rest, body: body})
		case kind == '.':
			current.items[len(current.items)-1].end(rest)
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

// is reports whether the item came to its end with this code.
func (i *item) is(code int) bool {
	return i != nil && i.ended && i.code == code
}

func (i *item) end(rest string) {
	code, limit, _ := strings.Cut(rest, " ")

	number, err := strconv.Atoi(code)
	if err != nil {
		return
	}

	i.code = number
	i.ended = true

	if bytes, valid := number64(limit); valid {
		i.limit = int(min(bytes, answerLimit))
	}
}

// answerLimit is more than any answer can hold.
const answerLimit = 1 << 30

// The codes that the script gives itself, next to those of the programs that it runs.
const (
	codeOK        = 0
	codeNothing   = 1
	codeNoFile    = 43
	codeClosed    = 44
	codeForeign   = 45
	codeAbsent    = 46
	codeOnDemand  = 47
	codeAddress   = 48
	codeUnsure    = 49
	codeSleeping  = 50
	codeSilent    = 51
	codeTooLarge  = 52
	codeLate      = 124
	codeNoTimeout = 125
	codeTimeOver  = 126
	codeNoProgram = 127
	codeKilled    = 137
	codeStopped   = 143
)

const (
	needsRoot = "it needs root"
	tookLong  = "it took too long"
)

// fault returns why an item says less than it should, and nothing when it is whole.
func (i *item) fault() string {
	switch {
	case i == nil || !i.ended:
		return "the answer broke off"
	case i.limit > 0 && len(i.body) >= i.limit:
		return "it is too large"
	default:
		return reasonOf(i.code)
	}
}

func reasonOf(code int) string {
	reasons := map[int]string{
		codeOK:        "",
		codeNoFile:    "it is not a file",
		codeClosed:    needsRoot,
		codeForeign:   "a user made it lead to a file of somebody else",
		codeAbsent:    "there is nothing",
		codeOnDemand:  "looking at it would mount it",
		codeAddress:   "it listens on an address that is not asked",
		codeUnsure:    "systemd did not tell whether a connection starts a service",
		codeSleeping:  "a connection would start the service behind it",
		codeSilent:    "it gave no answer in time",
		codeTooLarge:  "it is too large",
		codeLate:      tookLong,
		codeNoTimeout: "the server has no command to limit the time",
		codeTimeOver:  "the time was over",
		codeNoProgram: "the server has no program for it",
		codeKilled:    tookLong,
		codeStopped:   tookLong,
	}

	reason, known := reasons[code]
	if !known {
		return "it gave an error"
	}

	return reason
}

// get returns a section, or nil when it is not in the answer.
func (a answer) get(name string) *section {
	return a.sections[name]
}

// main returns the part of the section before its first item.
func (s *section) main() *item {
	if s == nil {
		return nil
	}

	return s.items[0]
}

// find returns the first item with this name, or nil.
func (s *section) find(name string) *item {
	if s == nil {
		return nil
	}

	return s.named[name]
}

// text returns what the item says, and nothing when there is no item.
func (i *item) text() string {
	if i == nil {
		return ""
	}

	return i.body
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
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			return line
		}
	}

	return ""
}

func number64(text string) (uint64, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(text), 10, 64)

	return value, err == nil
}
