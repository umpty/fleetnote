// Package probe holds the script that a server is asked to run, and reads its answer.
package probe

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

//go:embed probe.sh
var script string

// ErrNoAnswer means that the server did not run the script.
var ErrNoAnswer = errors.New("the server did not run the questions")

// ErrNotLinux means that the server runs something else.
var ErrNotLinux = errors.New("only Linux is read")

// Questions is the script for one server.
type Questions struct {
	mark    string
	sites   []string
	backups []string
}

// New makes questions with a mark that nobody on the server can know, so that no file there can pretend to be an answer.
// Sites are names to ask certificates for, and backups are paths to look in.
func New(sites, backups []string) Questions {
	return Questions{mark: "fleetnote-" + rand.Text(), sites: sites, backups: backups}
}

// WithMark returns the same questions with a known mark.
func (q Questions) WithMark(mark string) Questions {
	q.mark = mark

	return q
}

// Script returns the text to run.
func (q Questions) Script() string {
	var text strings.Builder

	text.WriteString("mark=" + q.mark + "\nsites=" + quote(strings.Join(q.sites, " ")) + "\neach_backup() {\n  :\n")

	for _, path := range q.backups {
		text.WriteString("  backup " + quote(path) + "\n")
	}

	return text.String() + "}\n" + script
}

func quote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// Read turns the output of the script into what is known about the server.
// An answer that was cut off gives what was complete.
func (q Questions) Read(name string, output []byte, asked, answered time.Time) (*server.Server, error) {
	found := &server.Server{Name: name}

	said := split(string(output), q.mark)
	if said.get("login") == nil || said.get("system") == nil {
		return found, ErrNoAnswer
	}

	system := said.get("system")
	if kernel := firstLine(system.main()); kernel != "Linux" {
		return found, fmt.Errorf("%w: this is %s", ErrNotLinux, safe.Line(kernel))
	}

	found.Reached = true
	found.Complete = said.complete
	found.Login = login(said.get("login"))
	found.System = operatingSystem(system)

	topics := reader{server: found, answer: said}
	topics.clock(asked, answered)
	topics.memory()
	topics.disks()
	topics.updates()
	topics.restart()
	topics.certificates()
	topics.jobs()
	topics.containers()
	topics.ports()
	topics.users()
	topics.backups()

	return found, nil
}

// reader fills in one server, topic by topic.
type reader struct {
	server *server.Server
	answer answer
}

func (r *reader) unread(what, why string) {
	r.server.Unread = append(r.server.Unread, server.Unread{What: what, Why: why})
}

func login(section *section) *server.Login {
	rows := lines(section.main())
	if len(rows) == 0 {
		return &server.Login{}
	}

	return &server.Login{User: safe.Line(rows[len(rows)-1]), Root: rows[0] == "0"}
}

// clock compares with the moment between asking and answering that lies closest to the time of the server, so that a slow
// answer does not look like a wrong clock.
func (r *reader) clock(asked, answered time.Time) {
	section := r.answer.get("clock")

	rows := lines(section.main())
	if len(rows) == 0 {
		return
	}

	seconds, valid := number(rows[0])
	if !valid {
		return
	}

	there := moment(seconds)
	here := there

	if there.Before(asked) {
		here = asked
	} else if there.After(answered) {
		here = answered
	}

	clock := &server.Clock{Server: there, Here: here.UTC().Truncate(time.Second)}

	if len(rows) > 1 {
		if booted, valid := number(rows[1]); valid {
			at := moment(booted)
			clock.BootedAt = &at
		}
	}

	clock.BootID = safe.Line(strings.TrimSpace(section.item("boot")))
	r.server.Clock = clock
}

const lastMoment = 1 << 37

// moment turns seconds into a time that can be written as a date with four digits for the year.
func moment(seconds uint64) time.Time {
	if seconds > lastMoment {
		return time.Unix(lastMoment, 0).UTC()
	}

	return time.Unix(int64(seconds), 0).UTC()
}
