//go:build !race

package fleet_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/change"
	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

const start = "@= login\n0\nroot\n@. 0 0\n@= system\nLinux\n6\n#1\nx86_64\nlab\n@. 0 0\n@= clock\n1798372805\n1798286400\n@. 0 0\n"

// Large answers of a server may not hold up the others.
//
//nolint:paralleltest // it measures time
func TestReadsLargeAnswersInTime(t *testing.T) {
	if os.Getenv("LARGE") == "" {
		t.Skip("LARGE is not set")
	}

	const (
		size    = 15 << 20
		people  = "@= users\n@. 0 0\n@> passwd\n"
		patient = 10 * time.Second
	)

	for _, test := range []struct{ name, front, row string }{
		{"jobs", "@= jobs\nyes\n@. 0 0\n@> user web\n", "* * * * * run%d x\n"},
		{"scripts", "@= jobs\nyes\n@. 0 0\n", "@> script /etc/cron.daily/%d\nabc -\n@. 0\n"},
		{"failed services", "@= jobs\nyes\n@. 0 0\n@> failed\nx\n@. 0\n@> failed units\n", "Id=%d.service\nResult=x\n\n"},
		{"timers", "@= jobs\nyes\n@. 0 0\n@> timers\n", "Id=%d.timer\nActiveState=active\nNextElapseUSecMonotonic=1d\n\n"},
		{"users", people, "u%[1]d:x:%[1]d:%[1]d::/:/bin/sh\n"},
		{"users with keys", people + "a:x:1:1::/:/bin/sh\n@. 0\n", "@> keys a\nssh-ed25519 AAAA %d\nssh-ed25519 AAAA\n@. 0\n"},
		{"groups", people + "a:x:1:1::/:/bin/sh\n@. 0\n@> group\n", "g%[1]d:x:%[1]d:a\n"},
		{"ports", "@= ports\n", "tcp 00000000:%04X 0 1\n"},
		{"updates", "@= updates\n@. 0 0\n@> dnf\nlist a 1\nwhole\n", "package p%d 1 2 True\n"},
		{"settings", "@= shown\n@. 0 0\n@= certificates\n@. 0 0\n@> settings\nparsed\n", "outside /srv/%d\n"},
		{"files", "@= shown\n@. 0 0\n@= certificates\n@. 0 0\n", "@> file /srv/%d\n@. 44\n"},
		{"disks", "@= disks\n@. 0 0\n", "@> local ext4 rw\n/dev/%[1]d\n/%[1]d\n1 10 1 1 1 1\n@. 0 0\n"},
		{"docker", "@= users\n@. 0 0\n@= containers\n@. 0 0\n@> docker\n", "/c%d|i|x|running|x|\n"},
		{"sections", "", "@= backups\n@> path /%d\n@. 0\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var text strings.Builder

			text.WriteString(start + test.front)

			for row := 0; text.Len() < size; row++ {
				fmt.Fprintf(&text, test.row, row)
			}

			text.WriteString("@. 0 0\n@= end\n")

			started := time.Now()

			before, after := understand(text.String()), understand(strings.ReplaceAll(text.String(), "1", "2"))
			if before == nil || after == nil || !after.Complete {
				t.Fatal("the answer was not read")
			}

			after.Changes = change.Between(before, after)
			check(t, &report.Report{Servers: []*server.Server{after}})

			spent := time.Since(started)
			t.Logf("%s, %d not read, %d changes", spent, len(after.Unread), len(after.Changes))

			if spent > patient {
				t.Errorf("it took %s", spent)
			}
		})
	}
}
