package fleet_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/umpty/fleetnote/internal/change"
	"github.com/umpty/fleetnote/internal/judge"
	"github.com/umpty/fleetnote/internal/page"
	"github.com/umpty/fleetnote/internal/probe"
	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

const mark = "fleetnote-TEST"

// understand reads an answer in which @ stands for the mark.
func understand(text string) *server.Server {
	marked := regexp.MustCompile(`(?m)^@([=>.])`).ReplaceAllString(text, "\n"+mark+"$1")
	questions := probe.New(probe.Options{Digest: func(text string) string { return strconv.Itoa(len(text)) }}).WithMark(mark)
	asked := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)

	found, err := questions.Read(web1, []byte(marked), asked, asked.Add(time.Second))
	if err != nil {
		return nil
	}

	found.Findings = judge.Findings(found)

	return found
}

// FuzzReport takes two answers of a server that may say anything, through everything that this program makes of them.
func FuzzReport(f *testing.F) {
	files, err := filepath.Glob("testdata/*")
	if err != nil {
		f.Fatal(err)
	}

	for _, file := range files {
		if text, err := os.ReadFile(file); err == nil { //nolint:gosec // these are the examples of this directory
			f.Add(string(text), string(text))
			f.Add(string(text), strings.ReplaceAll(string(text), "a", "b"))
		}
	}

	f.Fuzz(func(t *testing.T, first, second string) {
		before, after := understand(first), understand(second)
		if before == nil || after == nil {
			return
		}

		after.Changes = change.Between(before, after)
		after.ComparedWith = &time.Time{}
		check(t, &report.Report{Servers: []*server.Server{after}})
	})
}

func check(t *testing.T, made *report.Report) {
	t.Helper()

	document, err := made.JSON()
	if err != nil || !json.Valid(document) {
		t.Fatalf("JSON: %v", err)
	}

	if _, err = page.HTML(made); err != nil {
		t.Fatalf("HTML: %v", err)
	}

	for _, symbol := range made.Text(false) + string(document) {
		if symbol != '\n' && !unicode.IsPrint(symbol) {
			t.Fatalf("the report holds %U", symbol)
		}
	}

	plain := strings.ReplaceAll(string(document), `\\`, "")
	if found := regexp.MustCompile(`\\u00[01]\w|\\[nrtbf]`).FindString(plain); found != "" {
		t.Fatalf("the document holds %s", found)
	}
}
