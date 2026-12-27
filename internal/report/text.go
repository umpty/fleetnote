package report

import (
	"fmt"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const (
	bold   = "\x1b[1m"
	red    = "\x1b[31m"
	yellow = "\x1b[33m"
	dim    = "\x1b[2m"
	reset  = "\x1b[0m"
)

// Paint says whether text gets colour.
type Paint bool

func (p Paint) in(colour, text string) string {
	if !p {
		return text
	}

	return colour + text + reset
}

// Text returns the report for a terminal.
func (r *Report) Text(paint Paint) string {
	var page strings.Builder

	for i, one := range r.Servers {
		if i > 0 {
			page.WriteString("\n")
		}

		writeServer(&page, paint, one)
	}

	page.WriteString("\n" + r.Summary() + "\n")

	return page.String()
}

// Summary tells in one line how the servers are.
func (r *Report) Summary() string {
	parts := []string{words.Count(len(r.Servers), "server")}

	var lost, partial, faults, notices int

	for _, one := range r.Servers {
		switch {
		case !one.Reached:
			lost++
		case has(one.Findings, server.Fault):
			faults++
		case has(one.Findings, server.Notice):
			notices++
		default:
		}

		if one.Reached && !one.Complete {
			partial++
		}
	}

	for _, part := range []struct {
		amount int
		text   string
	}{
		{lost, "not read"},
		{partial, "read in part"},
		{faults, "with a fault"},
		{notices, "with a notice"},
	} {
		if part.amount > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", part.amount, part.text))
		}
	}

	return strings.Join(parts, ", ")
}

func has(findings []server.Finding, level server.Level) bool {
	return slices.ContainsFunc(findings, func(one server.Finding) bool { return one.Level == level })
}

func writeServer(page *strings.Builder, paint Paint, one *server.Server) {
	page.WriteString(paint.in(bold, one.Name))

	if !one.Reached {
		page.WriteString("\n")
		writeRow(page, paint.in(red, pad("not read")), one.Failure)

		if one.Advice != "" {
			writeRow(page, pad(""), one.Advice)
		}

		writeChanges(page, one)

		return
	}

	page.WriteString("  " + Headline(one) + "\n")

	if !one.Complete {
		writeRow(page, paint.in(red, pad("in part")), one.Failure)
	}

	for _, finding := range Findings(one) {
		colour := yellow
		if finding.Label == string(server.Fault) {
			colour = red
		}

		writeRow(page, paint.in(colour, pad(finding.Label)), finding.Text)
	}

	writeChanges(page, one)

	for _, fact := range Facts(one) {
		writeRow(page, paint.in(dim, pad(string(fact.Topic))), fact.Text)
	}

	for i, reason := range Unread(one) {
		label := ""
		if i == 0 {
			label = "not read"
		}

		writeRow(page, paint.in(dim, pad(label)), reason.String())
	}
}

func writeChanges(page *strings.Builder, one *server.Server) {
	for _, line := range Changed(one) {
		writeRow(page, pad(line.Label), line.Text)
	}
}

func writeRow(page *strings.Builder, label, text string) {
	page.WriteString("  " + label + text + "\n")
}

func pad(label string) string {
	const width = 14

	return fmt.Sprintf("%-*s", width, label)
}
