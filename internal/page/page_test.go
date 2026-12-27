package page_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/page"
	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

const hostile = `"'><script>alert(1)</script><img src=x onerror=alert(1)></style>{{.}}`

func now() time.Time {
	return time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
}

func before(length time.Duration) *time.Time {
	at := now().Add(-length)

	return &at
}

func day(t *testing.T, text string) *server.Date {
	t.Helper()

	date, err := server.ParseDate(text)
	if err != nil {
		t.Fatalf("ParseDate: %v", err)
	}

	return &date
}

func render(t *testing.T, servers ...*server.Server) string {
	t.Helper()

	made := report.Report{Version: "v1.2.3", Made: now(), Dates: "2026-12-26", Servers: servers}

	text, err := page.HTML(&made)
	if err != nil {
		t.Fatalf("HTML: %v", err)
	}

	return string(text)
}

func full(t *testing.T, name string) *server.Server {
	t.Helper()

	return &server.Server{
		Name: name, Reached: true, Complete: true, ComparedWith: before(words.Day),
		Login: &server.Login{User: name},
		Clock: &server.Clock{Server: now(), Here: now(), BootedAt: before(43 * words.Day)},
		System: &server.System{
			Name: name, Architecture: name, SupportEnds: day(t, "2025-05-31"), ExtendedEnds: day(t, "2030-04-23"), Support: name,
		},
		Updates: &server.Updates{Manager: name, SecurityKnown: true, Waiting: []server.Update{
			{Name: name, Installed: name, Available: name, Security: true}, {Name: name},
		}},
		Restart: &server.Restart{Needed: true, Reasons: []string{name}},
		Certificates: []*server.Certificate{
			{Names: []string{name, "lying around"}, Ends: *before(words.Day), Seen: []string{name}},
			{Names: []string{name}, Issuer: name, Ends: now().Add(30 * words.Day), InUse: true, SelfSigned: true, Fingerprint: strings.Repeat("ab", 32)},
		},
		FailedUnits: []server.Unit{{Name: name, Description: name, Result: name, Since: before(time.Hour)}},
		Jobs:        []server.Job{{Name: name, When: name, User: name, Last: before(time.Hour), Kind: "timer"}},
		Disks:       []server.Disk{{Mount: name, Device: name, Kind: name, Size: 100, Used: 88, Available: 12}, {Mount: "/iso", Kind: "xfs", Used: 1, ReadOnly: true}},
		Memory:      &server.Memory{Total: 8 << 30, Available: 2 << 30},
		Containers:  []server.Container{{Name: name, State: "running", Image: name, Health: name, Built: before(words.Day)}, {Name: name, State: name}},
		Ports:       []server.Port{{Port: 22, Protocol: "tcp", Program: name, User: name, Addresses: []string{name}, Open: true}, {Port: 53}},
		Users:       []server.User{{Name: name, Shell: name, Admin: name, Keys: []server.Key{{Kind: name, Fingerprint: name, Comment: name}}}},
		Backups:     []server.Backup{{Name: name, Last: before(5 * time.Hour)}, {Name: "b", Last: before(3 * words.Day)}},
		Unread:      []server.Unread{{What: name, Why: name}},
		Findings:    []server.Finding{{Level: server.Notice, Topic: server.TopicDisk, Text: name}, {Level: server.Fault, Topic: server.TopicJobs, Text: name}},
		Changes:     []server.Change{{Topic: server.TopicUsers, Text: name}},
	}
}

func TestNothingOfAServerBecomesMarkup(t *testing.T) {
	t.Parallel()

	one := full(t, hostile)
	text := render(t, one, &server.Server{Name: hostile, Failure: hostile, Advice: hostile})

	// What the page itself is made of appears in a page about a harmless server as well. Only the lengths of texts differ.
	tags := regexp.MustCompile(`<[a-zA-Z/!][^>]*>`)
	text = strings.ReplaceAll(text, ` class="short"`, "")
	plain := render(t, full(t, "x"), &server.Server{Name: "x", Failure: "x", Advice: "x"})
	plain = strings.ReplaceAll(plain, ` class="short"`, "")

	got, want := tags.FindAllString(text, -1), tags.FindAllString(plain, -1)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("a hostile server changes the markup:\n%q\nwant\n%q", got, want)
	}

	if amount := strings.Count(text, "alert(1)"); amount < 60 {
		t.Errorf("the page shows %d of the hostile texts, want all", amount/2)
	}
}

func TestRunsAndLoadsNothing(t *testing.T) {
	t.Parallel()

	text := render(t, full(t, "web1"))

	for _, unwanted := range []string{"<script", "javascript:", "http://", "https://", "url(", "@import", " on", " src=", " style="} {
		if at := strings.Index(regexp.MustCompile(`>[^<]*<`).ReplaceAllString(strings.ReplaceAll(text, "\n", " "), "><"), unwanted); at >= 0 {
			t.Errorf("the page has %q in it", unwanted)
		}
	}

	style := regexp.MustCompile(`(?s)<style>(.*)</style>`).FindStringSubmatch(text)
	sum := sha256.Sum256([]byte(style[1]))

	if policy := "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(html.UnescapeString(text), policy) {
		t.Errorf("the page does not have the policy %q", policy)
	}
}

func TestShowsEachTopicInShort(t *testing.T) {
	t.Parallel()

	const spoken = `"><span class="hidden">`

	text := render(t, full(t, "web1"))
	for _, want := range []string{
		`<td data-topic="support">2030-04-23</td>`,
		`<td data-topic="updates">2</td>`,
		`<td data-topic="restart">needed</td>`,
		`<td data-topic="certificates">30 days</td>`,
		`<td data-topic="jobs" class="fault` + spoken + `fault: </span>1 failed</td>`,
		`<td data-topic="disk" class="notice` + spoken + `notice: </span>88%</td>`,
		`<td data-topic="memory">75%</td>`,
		`<td data-topic="containers">1 of 2</td>`,
		`<td data-topic="ports">1 open</td>`,
		`<td data-topic="users">1</td>`,
		`<td data-topic="backup">3 days</td>`,
		`<span class="kind">changed</span><span>web1</span>`,
		`<td data-topic="signed by" class="short">itself</td>`,
		`<td data-topic="kind" class="short">xfs, read only</td>`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func TestShowsWhatIsNotKnownAndWhatIsNot(t *testing.T) {
	t.Parallel()

	short := func(one *server.Server) string {
		cells := regexp.MustCompile(`<td data-topic="[a-z]*"[^>]*>([^<]*)</td>`).FindAllStringSubmatch(strings.Split(render(t, one), "</table>")[0], -1)
		texts := make([]string, 0, len(cells))

		for _, cell := range cells {
			texts = append(texts, cell[1])
		}

		return strings.Join(texts, "|")
	}

	bare := func() *server.Server {
		return &server.Server{Name: "web1", Reached: true, Failure: "it broke off", Login: &server.Login{}, System: &server.System{}}
	}

	if got, want := short(bare()), strings.TrimSuffix(strings.Repeat("unknown|", 11), "|"); got != want {
		t.Errorf("cells = %s, want %s", got, want)
	}

	one := bare()
	one.Clock = &server.Clock{Here: now()}
	one.System = &server.System{Rolling: true}
	one.Updates = &server.Updates{}
	one.Restart = &server.Restart{}
	one.Certificates = []*server.Certificate{{Ends: now()}}
	one.Jobs = []server.Job{}
	one.Containers = []server.Container{}
	one.Backups = []server.Backup{}

	if got, want := short(one), "rolling|none|no|none seen|0|unknown|unknown|none|unknown|unknown|none seen"; got != want {
		t.Errorf("cells = %s, want %s", got, want)
	}

	one.Certificates[0].InUse = true
	one.Backups = []server.Backup{{Note: "it has not run since the start"}}
	one.System = &server.System{SupportEnds: day(t, "2028-06-30")}

	if got, want := short(one), "2028-06-30|none|no|ended|0|unknown|unknown|none|unknown|unknown|unknown"; got != want {
		t.Errorf("cells = %s, want %s", got, want)
	}

	one.Backups = append(one.Backups, server.Backup{Failed: true})
	if got := short(one); !strings.HasSuffix(got, "|failed") {
		t.Errorf("cells = %s, want a failed backup", got)
	}
}

func TestShowsWhatIsKnownInPart(t *testing.T) {
	t.Parallel()

	one := full(t, "web1")
	one.FailedUnits = nil
	one.Updates.Missing = []string{"a"}
	one.Containers = []server.Container{}
	one.Unread = []server.Unread{{Topic: server.TopicJobs}, {Topic: server.TopicContainers}}
	one.Findings = nil
	one.Users[0].Keys = []server.Key{{Kind: "ssh-ed25519", Limited: true}}

	text := html.UnescapeString(render(t, one))
	for _, want := range []string{
		fmt.Sprintf(`<td data-topic="updates">%d+</td>`, len(one.Updates.Waiting)), fmt.Sprintf(`<td data-topic="jobs">%d+</td>`, len(one.Jobs)),
		`<td data-topic="containers">none seen</td>`, "ssh-ed25519, with limits",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the page", want)
		}
	}

	one.Jobs, one.Updates.Waiting = []server.Job{}, nil

	text = render(t, one)
	if !strings.Contains(text, `<td data-topic="jobs">none seen</td>`) || strings.Contains(text, `<td data-topic="updates">none</td>`) {
		t.Error("the page says none for what was not read")
	}
}

func TestStopsALongTable(t *testing.T) {
	t.Parallel()

	one := full(t, "web1")
	one.Ports = make([]server.Port, 5000)

	text := render(t, one)
	if !strings.Contains(text, ">and 3000 more</td>") || strings.Count(text, "<tr>") > 2100 {
		t.Errorf("the page has %d rows and no end of the table", strings.Count(text, "<tr>"))
	}
}

// TestWritesASample writes a page to look at when SAMPLE names a file.
func TestWritesASample(t *testing.T) {
	t.Parallel()

	path := os.Getenv("SAMPLE")
	if path == "" {
		t.Skip("SAMPLE is not set")
	}

	long := strings.Repeat("a-very-long-name-", 8)
	text := render(t, full(t, "web1"), full(t, hostile), full(t, long), &server.Server{Name: long, Failure: hostile, ComparedWith: before(words.Day)})

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { //nolint:gosec // whoever runs the test names this file
		t.Fatalf("write: %v", err)
	}
}
