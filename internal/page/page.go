// Package page writes the report as one HTML file that needs nothing else and runs nothing.
package page

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

//go:embed page.css
var style string

//go:embed page.html
var layout string

const (
	minute   = "2006-01-02 15:04"
	mostRows = 2000
)

type page struct {
	Style     template.CSS
	StyleHash string
	Summary   string
	Made      string
	Version   string
	Dates     string
	Topics    []server.Topic
	Servers   []row
}

type row struct {
	Anchor   string
	Name     string
	System   string
	Headline string
	Reached  bool
	Failure  string
	Cells    []cell
	Notes    []note
	Facts    []fact
}

type cell struct {
	Topic  server.Topic
	Text   string
	Class  string
	Spoken string
}

type note struct {
	Kind  string
	Class string
	Text  string
}

type fact struct {
	Topic server.Topic
	Text  string
	Heads []string
	Rows  [][]entry
}

type entry struct {
	Head string
	Text string
	Code bool
}

// Short reports whether the text stays on one line.
func (e entry) Short() bool {
	const most = 24

	return utf8.RuneCountInString(e.Text) <= most
}

// HTML returns the page.
func HTML(made *report.Report) ([]byte, error) {
	parsed, err := template.New("page").Parse(layout)
	if err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}

	sum := sha256.Sum256([]byte(style))
	content := page{
		Style:     template.CSS(style), //nolint:gosec // it comes from this directory
		StyleHash: "sha256-" + base64.StdEncoding.EncodeToString(sum[:]),
		Summary:   made.Summary(),
		Made:      made.Made.Format(minute),
		Version:   made.Version,
		Dates:     made.Dates,
		Topics:    topics(),
	}

	for i, one := range made.Servers {
		content.Servers = append(content.Servers, describe("s"+strconv.Itoa(i+1), one))
	}

	var text bytes.Buffer
	if err := parsed.Execute(&text, content); err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}

	return text.Bytes(), nil
}

func describe(anchor string, one *server.Server) row {
	described := row{Anchor: anchor, Name: one.Name, Reached: one.Reached, Failure: one.Failure, Notes: notes(one)}
	if !one.Reached {
		return described
	}

	described.System = one.System.Name
	described.Headline = report.Headline(one)

	for _, topic := range topics() {
		described.Cells = append(described.Cells, summarize(one, topic))
	}

	for _, known := range report.Facts(one) {
		heads, rows := table(one, known.Topic)
		if left := len(rows) - mostRows; left > 0 {
			rows = append(rows[:mostRows:mostRows], line(fmt.Sprintf("and %d more", left)))
		}

		for _, row := range rows {
			for i := range row {
				row[i].Head = heads[i]
			}
		}

		described.Facts = append(described.Facts, fact{Topic: known.Topic, Text: known.Text, Heads: heads, Rows: rows})
	}

	return described
}

func notes(one *server.Server) []note {
	var found []note

	if one.Failure != "" {
		kind := "in part"
		if !one.Reached {
			kind = "not read"
		}

		found = append(found, note{Kind: kind, Class: string(server.Fault), Text: one.Failure})
	}

	if one.Advice != "" {
		found = append(found, note{Text: one.Advice})
	}

	for _, finding := range one.Findings {
		found = append(found, note{Kind: string(finding.Level), Class: string(finding.Level), Text: finding.Text})
	}

	for _, line := range report.Changed(one) {
		found = append(found, note{Kind: line.Label, Text: line.Text})
	}

	for i, reason := range report.Unread(one) {
		kind := ""
		if i == 0 {
			kind = "not read"
		}

		found = append(found, note{Kind: kind, Text: reason.String()})
	}

	return found
}

func date(at *time.Time) string {
	if at == nil {
		return ""
	}

	return at.Format(minute)
}
