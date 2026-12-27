package probe_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/probe"
	"github.com/umpty/fleetnote/internal/server"
)

const mark = "fleetnote-TEST"

func moment(t *testing.T, text string) time.Time {
	t.Helper()

	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatalf("time: %v", err)
	}

	return at
}

// answer writes the sections of a script as a server would, with @ at the start of a line for the mark.
func answer(text string) []byte {
	return regexp.MustCompile(`(?m)^@([=>!])`).ReplaceAll([]byte("motd\n"+text), []byte(mark+"$1"))
}

func read(t *testing.T, text string) *server.Server {
	t.Helper()

	asked := moment(t, "2026-12-27T12:00:00Z")

	found, err := probe.New(nil, nil).WithMark(mark).Read("web1", answer(text), asked, asked.Add(10*time.Second))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	return found
}

// equal compares two values by their JSON.
func equal(t *testing.T, what string, got any, want string) {
	t.Helper()

	text, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}

	if string(text) != want {
		t.Errorf("%s = %s\nwant %s", what, text, want)
	}
}

const head = "\n@= login\n1000\nops\n\n@= system\nLinux\n6.12.1\n#1 SMP\nx86_64\n"

func TestEveryScriptHasItsOwnMark(t *testing.T) {
	t.Parallel()

	first, second := probe.New(nil, nil).Script(), probe.New(nil, nil).Script()
	if first == second || !strings.HasPrefix(first, "mark=fleetnote-") {
		t.Errorf("two scripts start with %q and %q", first[:40], second[:40])
	}
}

func TestQuotesWhatComesFromTheList(t *testing.T) {
	t.Parallel()

	script := probe.New([]string{"a.example", "b.example"}, []string{"/srv/it's; id", "/srv/$(id)"}).WithMark(mark).Script()
	want := "mark=" + mark + "\nsites='a.example b.example'\neach_backup() {\n  :\n" +
		"  backup '/srv/it'\\''s; id'\n  backup '/srv/$(id)'\n}\n"

	if !strings.HasPrefix(script, want) {
		t.Errorf("the script starts with\n%s\nwant\n%s", script[:len(want)], want)
	}
}

func TestReadsASystem(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@> release
# comment
ID=debian
NAME="Debian GNU/Linux"
VERSION_ID="12"
PRETTY_NAME='Debian GNU/Linux 12 (bookworm)'
broken

@> debian
12.8

@> container
none

@= end
`)

	if !got.Reached || !got.Complete {
		t.Errorf("Read = %+v, want a complete answer", got)
	}

	equal(t, "login", got.Login, `{"user":"ops","root":false}`)
	equal(t, "system", got.System, `{"id":"debian","version":"12.8","name":"Debian GNU/Linux 12.8 (bookworm)",`+
		`"kernel":"6.12.1","architecture":"x86_64","rolling":false,"support_ends":"2028-06-30","extended_ends":null,`+
		`"support":"by the LTS team from 2026-07-11","support_sold":false}`)
}

func TestReadsTheClock(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, seconds, here string }{
		{"in between", "1798372805", "2026-12-27T12:00:05Z"},
		{"ahead", "1798376400", "2026-12-27T12:00:10Z"},
		{"behind", "1798369200", "2026-12-27T12:00:00Z"},
		{"absurd", "99999999999999999", "2026-12-27T12:00:10Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			clock := read(t, head+"\n@= clock\n"+test.seconds+"\n1798286400\n\n@> boot\nabc\n\n@= end\n").Clock
			if !clock.Here.Equal(moment(t, test.here)) || !clock.BootedAt.Equal(moment(t, "2026-12-26T12:00:00Z")) || clock.BootID != "abc" {
				t.Errorf("clock = %+v, want here %s", clock, test.here)
			}

			if year := clock.Server.Year(); year > 9999 {
				t.Errorf("year = %d, which no format holds", year)
			}
		})
	}
}

func TestReadsMemoryAndDisks(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@= memory
MemTotal: 1000
MemFree: 100
Buffers: 20
Cached: 30
SwapTotal: 10
SwapFree: 5
Broken: x

@= disks

@> local ext4 rw,relatime
/dev/sda1
/srv/a\040b\011
4096 100 40 30 10 20

@> local ext4 rw
/dev/sda2
/
4096 100 40 30 1000 900

@> local ext4 rw
/dev/sda2
/var/lib/bind
4096 100 40 30 1000 900

@> local vfat ro
/dev/sda3
/boot
512 0 0 0 0 0

@> local xfs ro
/dev/sdb1
/data

@! disk 124

@> local xfs ro
/dev/sdb2
/iso
1 10 0 0 0 0

@> local overlay rw
overlay
/var/lib/docker/overlay2/x/merged
4096 100 40 30 1000 900

@> network nfs4 rw
nas:/a
/mnt/nas

@> local ext4 rw
/dev/sdc
/bad
1 2 x 4 5 6

@> local
@= end
`)

	equal(t, "memory", got.Memory, `{"total":1024000,"available":153600,"swap_total":10240,"swap_available":5120}`)

	// More free files than files is impossible, and may not count backwards.
	equal(t, "disks", got.Disks, `[`+
		`{"mount":"/","device":"/dev/sda2","kind":"ext4","read_only":false,`+
		`"size":409600,"used":245760,"available":122880,"files":1000,"files_free":900},`+
		`{"mount":"/iso","device":"/dev/sdb2","kind":"xfs","read_only":true,`+
		`"size":10,"used":10,"available":0,"files":0,"files_free":0},`+
		`{"mount":"/srv/a b\u003cU+0009\u003e","device":"/dev/sda1","kind":"ext4","read_only":false,`+
		`"size":409600,"used":245760,"available":122880,"files":10,"files_free":10}]`)
	equal(t, "unread", got.Unread, `[{"what":"disk /data","why":"it gave no answer"},{"what":"disk /mnt/nas","why":"it is on the network"}]`)
}

func TestLeavesOutASectionThatBrokeOff(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= memory\nMemTotal: 1000\nMemAvailable: 9")
	if got.Complete || got.Memory != nil || got.System == nil {
		t.Errorf("Read = %+v, want a system and no memory", got)
	}
}

func TestDoesNotBelieveAMarkInsideALine(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= memory\nMemTotal: 1000\nx"+mark+"= end\n")
	if got.Complete {
		t.Error("the answer counts as complete, though the mark is not at the start of a line")
	}
}

func TestRefusesOtherAnswers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, text string
		want       error
	}{
		{"nothing", "", probe.ErrNoAnswer},
		{"another program", "This account is currently not available.\n", probe.ErrNoAnswer},
		{"only a login", "\n@= login\n0\nroot\n", probe.ErrNoAnswer},
		{"another mark", "\nfleetnote-OTHER= login\n0\n\nfleetnote-OTHER= system\nLinux\n\nfleetnote-OTHER= end\n", probe.ErrNoAnswer},
		{"empty mark", "\n" + mark + "\n\n@> x\n", probe.ErrNoAnswer},
		{"another system", "\n@= login\n0\nroot\n\n@= system\nFreeBSD\n\n@= end\n", probe.ErrNotLinux},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if _, err := probe.New(nil, nil).WithMark(mark).Read("web1", answer(test.text), time.Now(), time.Now()); !errors.Is(err, test.want) {
				t.Errorf("Read = %v, want %v", err, test.want)
			}
		})
	}
}

func FuzzReadsAnything(f *testing.F) {
	f.Add(head + "\n@= clock\n1\n2\n\n@= disks\n\n@> local ext4 rw\na\nb\n1 2 1 1 1 1\n\n@= end\n")

	f.Fuzz(func(_ *testing.T, text string) {
		//nolint:errcheck // any error will do, as long as it comes back
		_, _ = probe.New(nil, nil).WithMark(mark).Read("web1", answer(text), time.Now(), time.Now())
	})
}
