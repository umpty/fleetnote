// Package probe holds the script that a server is asked to run, and reads its answer.
package probe

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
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
	limit   time.Duration
	digest  func(text string) string
}

// Options say what to ask besides what is asked of every server.
type Options struct {
	// Sites are names to ask certificates for, and Backups are paths to look in.
	Sites, Backups []string
	// Limit is the time after which the script starts nothing new.
	Limit time.Duration
	// Digest makes a short text of a longer one that nobody can guess back.
	Digest func(text string) string
}

// New makes questions with a mark that nobody on the server can know, so that no file there can pretend to be an answer.
func New(options Options) *Questions {
	return &Questions{
		mark: "fleetnote-" + rand.Text(), sites: options.Sites, backups: options.Backups,
		limit: options.Limit, digest: options.Digest,
	}
}

// WithMark returns the same questions with a known mark.
func (q *Questions) WithMark(mark string) *Questions {
	known := *q
	known.mark = mark

	return &known
}

// Script returns the text to run.
func (q *Questions) Script() string {
	var text strings.Builder

	text.WriteString("mark=" + q.mark + "\nsites=" + quote(strings.Join(q.sites, " ")) + "\nlimit=" +
		strconv.Itoa(int(q.limit.Seconds())) + "\neach_backup() {\n  :\n")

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
func (q *Questions) Read(name string, output []byte, asked, answered time.Time) (*server.Server, error) {
	found := &server.Server{Name: name}

	said := split(string(output), q.mark)
	if said.get("login") == nil || said.get("system") == nil {
		return found, ErrNoAnswer
	}

	system := said.get("system")
	if kernel := firstLine(system.main().text()); kernel != "Linux" {
		return found, fmt.Errorf("%w: this is %s", ErrNotLinux, safe.Line(kernel))
	}

	found.Reached = true
	found.Complete = said.complete
	found.Login = login(said.get("login"))
	found.System = operatingSystem(system)

	from := reader{server: found, answer: said, digest: q.digest, said: map[server.Unread]bool{}}
	from.clock(asked, answered)

	for _, part := range []struct {
		topic server.Topic
		read  func()
	}{
		{server.TopicMemory, from.memory},
		{server.TopicDisk, from.disks},
		{server.TopicUpdates, from.updates},
		{server.TopicRestart, from.restart},
		{server.TopicJobs, from.jobs},
		{server.TopicContainers, from.containers},
		{server.TopicPorts, from.ports},
		{server.TopicUsers, from.users},
		{server.TopicCertificates, from.certificates},
		{server.TopicBackup, from.backups},
	} {
		from.topic = part.topic
		part.read()
	}

	return found, nil
}

// reader fills in one server, topic by topic.
type reader struct {
	server *server.Server
	answer answer
	digest func(text string) string
	known  map[string]string
	// said holds what was named as not read, because several parts can have the same fault.
	said map[server.Unread]bool
	// topic is the one that is read now.
	topic server.Topic
}

// ids returns the number of each account by its name.
func (r *reader) ids() map[string]string {
	if r.known == nil {
		r.known = map[string]string{}
		for _, one := range accounts(r.answer.get("users").find("passwd").text()) {
			r.known[one.name] = one.id
		}
	}

	return r.known
}

func (r *reader) unread(what, why string) {
	if why == needsRoot && r.server.Login.Root {
		why = "it was refused, also to root"
	}

	one := server.Unread{Topic: r.topic, What: what, Why: why}
	if !r.said[one] {
		r.said[one] = true
		r.server.Unread = append(r.server.Unread, one)
	}
}

// whole reports whether an item was read to its end. When it was not, what it would have told is named as not read.
func (r *reader) whole(item *item, what string) bool {
	why := item.fault()
	if why == "" {
		return true
	}

	r.unread(what, why)

	return false
}

// rows returns the lines of an item. More of them than anybody reads are left out, and that is said.
func (r *reader) rows(item *item, what string) []string {
	rows := lines(item.text())
	if len(rows) > mostRows {
		r.unread(what, fmt.Sprintf("it has %d lines, and only the first %d are read", len(rows), mostRows))
		rows = rows[:mostRows]
	}

	return rows
}

func login(section *section) *server.Login {
	rows := lines(section.main().text())
	if len(rows) == 0 {
		return &server.Login{}
	}

	return &server.Login{User: safe.Line(rows[len(rows)-1]), Root: rows[0] == "0"}
}

// clock compares with the moment between asking and answering that lies closest to the time of the server, so that a slow
// answer does not look like a wrong clock.
func (r *reader) clock(asked, answered time.Time) {
	section := r.answer.get("clock")

	rows := lines(section.main().text())
	if len(rows) == 0 {
		return
	}

	seconds, valid := number64(rows[0])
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
		if booted, valid := number64(rows[1]); valid {
			at := moment(booted)
			clock.BootedAt = &at
		}
	}

	clock.BootID = safe.Line(strings.TrimSpace(section.find("boot").text()))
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
