package probe_test

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReadsJobs(t *testing.T) {
	t.Parallel()

	got := read(t, head+clock+`
@= jobs
yes

@> failed
broken.service
other.service
08baa0453effe2a91bd0f64f93d5d01e9289f5e05c762e7d20a8deea3a36c8a3-285979de53abaab3.service

@> failed units
Result=exit-code
Id=broken.service
Description=Broken by design
StateChangeTimestamp=Sat 2026-12-26 23:58:09 UTC

Id=other.service
Description=other.service

Id=08baa0453effe2a91bd0f64f93d5d01e9289f5e05c762e7d20a8deea3a36c8a3-285979de53abaab3.service

@> timers
Id=08baa0453effe2a91bd0f64f93d5d01e9289f5e05c762e7d20a8deea3a36c8a3-285979de53abaab3.timer
ActiveState=active

NextElapseUSecRealtime=
NextElapseUSecMonotonic=1d 1h 5.5s
LastTriggerUSec=
Id=clean.timer
Triggers=clean.service
ActiveState=active

NextElapseUSecRealtime=Mon 2026-12-28 00:00:00 UTC
NextElapseUSecMonotonic=0
LastTriggerUSec=Sun 2026-12-27 00:00:06 UTC
Id=restic.timer
Triggers=restic.service
ActiveState=active

Id=idle.timer
Triggers=idle.service
ActiveState=inactive

NextElapseUSecRealtime=n/a
Id=broken.timer
Triggers=broken.service
ActiveState=active

@> services
Result=success
ExecMainExitTimestamp=
Id=clean.service

Result=success
ExecMainExitTimestamp=Sun 2026-12-27 00:00:09 UTC
Id=restic.service

Result=exit-code
ExecMainExitTimestamp=Sat 2026-12-26 23:58:09 UTC
Id=broken.service

@> script /etc/cron.daily/logrotate
abcdef  -

@> script /etc/periodic/15min/closed
@. 44

@> folder /etc/cron.weekly
@. 44
`+tail)

	equal(t, "failed", got.FailedUnits, `[{"name":"broken.service","description":"Broken by design","result":"exit-code",`+
		`"since":"2026-12-26T23:58:09Z"},{"name":"other.service","since":null}]`)
	equal(t, "jobs", got.Jobs, `[{"kind":"timer","name":"clean.timer","last":null,"next":"2026-12-27T13:00:00Z"},`+
		`{"kind":"timer","name":"restic.timer","last":"2026-12-27T00:00:06Z","next":"2026-12-28T00:00:00Z","result":"ok"},`+
		`{"kind":"timer","name":"broken.timer","last":null,"next":null,"result":"failed"},`+
		`{"kind":"script","name":"logrotate","when":"daily","user":"root","last":null,"next":null,"digest":"#6"},`+
		`{"kind":"script","name":"closed","when":"15min","user":"root","last":null,"next":null}]`)
	expectUnread(t, got, "contents of /etc/periodic/15min/closed: it needs root", "scripts in /etc/cron.weekly: it needs root")
}

// Only an answer of the one who knows tells that no service failed.
func TestDoesNotCallServicesFineWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, answer, failed string
		unread               []string
	}{
		{"none failed", "yes\n\n@> failed\n\n@> timers\n", "[]", nil},
		{
			"no connection", "yes\n\n@> failed\n@. 1\n\n@> timers\n@. 1\n", null,
			[]string{"failed services: systemd gave no answer", "timers: systemd gave no answer"},
		},
		{
			"too slow", "yes\n\n@> failed\n@. 124\n\n@> timers\n@. 126\n", null,
			[]string{"failed services: systemd gave no answer", "timers: systemd gave no answer"},
		},
		{"only their names", "yes\n\n@> failed\na.service\n\n@> failed units\n@. 1\n\n@> timers\n", `[{"name":"a.service","since":null}]`, nil},
		{
			"no bus", "bus\n", null,
			[]string{
				"failed services: the message bus is stopped, and a question would start it",
				"timers: the message bus is stopped, and a question would start it",
			},
		},
		{"neither", "none\n", null, []string{"failed services: neither systemd nor OpenRC runs here"}},
		{"OpenRC", "none\n\n@> openrc\nnginx\n", `[{"name":"nginx","since":null}]`, nil},
		{"OpenRC with an error", "none\n\n@> openrc\n@. 2\n", null, []string{"failed services: it gave an error"}},
		{
			"timers without results", "yes\n\n@> failed\n\n@> timers\nId=a.timer\nActiveState=active\n\n@> services\n@. 1\n", "[]",
			[]string{"results of timers: systemd gave no answer"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= jobs\n"+test.answer+tail)
			equal(t, "failed", got.FailedUnits, test.failed)
			expectUnread(t, got, test.unread...)
		})
	}
}

func TestNamesTheTablesThatAreClosed(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n\n@> table /etc/cron.d/x\n@. 44\n\n@> user web\n@. 52\n"+
		"\n@> tables /etc/cron.d\n@. 44\n\n@> crontabs\n@. 44\n\n@> own\nno crontab for ops\n@. 1\n"+tail)
	equal(t, "jobs", got.Jobs, "[]")
	expectUnread(t, got, "crontab /etc/cron.d/x: it needs root", "crontab of web: it is too large", "crontabs in /etc/cron.d: it needs root",
		"crontabs of other users: it needs root")

	got = read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n\n@> own\n@daily run\n"+tail)
	equal(t, "jobs", got.Jobs, `[{"kind":"cron","name":"run","when":"@daily","user":"ops","last":null,"next":null,"digest":"#3"}]`)

	got = read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n\n@> own\nyou are not allowed to use this program\n@. 1\n"+tail)
	expectUnread(t, got, "crontab of ops: it gave an error")
}

const (
	mysql   = "mysql"
	unnamed = "a command"
	runs    = "run"
)

// Every line holds the word secret, or a part of it, in a place where somebody could have a password.
func TestShowsNoArgumentOfAJob(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ line, want string }{
		{"5 4 * * * PGPASSWORD=secret pg_dump -U x db > /srv/x.sql", "pg_dump"},
		{"@daily fetch -u me:secret https://example.org", "fetch"},
		{"* * * * * cd /srv/app && TOKEN='a; secret' ./run.sh --key=secret 2>&1 | logger -t x", "cd"},
		{"* * * * * mysqldump -pS3cret!secret db", "mysqldump"},
		{"* * * * * curl -s https://x.example/{secret}", "curl"},
		{"* * * * * mysql -p'x;secret' db", mysql},
		{`* * * * * mysql -px\;secret db`, mysql},
		{"* * * * * run %secret", runs},
		{"* * * * * A='x secret' B=\"y \\\" secret\" run", runs},
		{"* * * * * A=$(cat secret) run", unnamed},
		{"* * * * * A=\"$(cat secret)\" run", unnamed},
		{"* * * * * A=`cat secret` run", unnamed},
		{"* * * * * A=${X:-secret} run", unnamed},
		{"* * * * * A='secret", unnamed},
		{`* * * * * A="secret%x" run`, unnamed},
		{"* * * * * A=secret;secret", unnamed},
		{"* * * * * A=secret", unnamed},
		{`* * * * * A=x\ secret run`, runs},
		{"* * * * * 'secret' x", unnamed},
		{`* * * * * "secret" x`, unnamed},
		{"* * * * * $(secret) x", unnamed},
		{"* * * * * (secret) x", unnamed},
		{"* * * * * $secret x", unnamed},
		{"* * * * * sec*ret x", unnamed},
		{"* * * * * !secret", unnamed},
		{"* * * * * https://me:secret@example.org", unnamed},
		{"* * * * * run&>/dev/null & other", runs},
		{"-* * * * * run secret", runs},
		{"*/5 1-3,7 * jan-mar sun run", runs},
	} {
		t.Run(test.line, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= jobs\nyes\n\n@> user ops\n"+test.line+"\n"+tail)
			if len(got.Jobs) != 1 || got.Jobs[0].Name != test.want || got.Jobs[0].User != "ops" || got.Jobs[0].Digest == "" {
				t.Errorf("jobs = %+v, want %q", got.Jobs, test.want)
			}
		})
	}
}

func TestDoesNotShowALineThatIsNoJob(t *testing.T) {
	t.Parallel()

	const table = "\n@> table /etc/cron.d/x\n"

	for _, line := range []string{
		"secret", "1 2 3 secret", "a b c d e root secret", "* * * * secret root run", "@secret root run", "* * * * * secret run", "* * * * *", "@daily secret",
	} {
		got := read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n"+table+line+"\n\n@= users\n\n@> passwd\nroot:x:0:0::/:/bin/sh\n"+tail)
		equal(t, "jobs", got.Jobs, "[]")

		if len(got.Unread) == 0 || got.Unread[0].What != "1 line of the table /etc/cron.d/x" {
			t.Errorf("%s: unread = %+v", line, got.Unread)
		}

		for _, unread := range got.Unread {
			if strings.Contains(unread.What+unread.Why, "secret") {
				t.Errorf("%s: a secret is in %+v", line, unread)
			}
		}
	}
}

func TestReadsTheTableOfTheSystem(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= jobs\nyes\n\n@> table /etc/crontab\n# x\nSHELL=/bin/sh\nPATH = /bin\n"+
		"17 *\t* * *\troot\tcd / && run-parts --report /etc/cron.hourly\n5 1 * * 7  web  /srv/run a\n@reboot web x\n"+
		"\n@= users\n\n@> passwd\nroot:x:0:0::/:/bin/sh\nweb:x:9:9::/:/bin/sh\n"+tail)
	equal(t, "jobs", got.Jobs, `[{"kind":"cron","name":"/srv/run","when":"5 1 * * 7","user":"web","last":null,"next":null,"digest":"#10"},`+
		`{"kind":"cron","name":"x","when":"@reboot","user":"web","last":null,"next":null,"digest":"#1"}]`)
}

func TestLeavesOutOnlyTheFoldersOfTheSystem(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		command string
		shown   bool
	}{
		{"cd / && run-parts --report /etc/cron.hourly", false},
		{"test -x /usr/sbin/anacron || { cd / && run-parts --report /etc/cron.daily; }", false},
		{"test -x /usr/sbin/anacron || ( cd / && run-parts --report /etc/cron.daily )", false},
		{"run-parts /etc/cron.hourly", false},
		{"nice run-parts /etc/cron.daily", false},
		{"run-parts /etc/periodic/15min", false},
		{"run-parts /etc/cron.other", true},
		{"fetch; run-parts /etc/cron.daily", true},
		{"run-parts /etc/cron.daily; fetch", true},
	} {
		got := read(t, head+"\n@= jobs\nyes\n\n@> user ops\n@daily "+test.command+"\n"+tail)
		if (len(got.Jobs) == 1) != test.shown {
			t.Errorf("%s: jobs = %+v", test.command, got.Jobs)
		}
	}
}

func TestReadsAnacron(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n\n@> anacron\nSHELL=/bin/sh\n# x\n1\t5\tcron.daily\tnice run-parts /etc/cron.daily\n"+
		"7 25 mine /srv/run secret\n@monthly 45 more X=secret /srv/other\nsecret 1 x run\n3 4 5\n"+tail)
	equal(t, "jobs", got.Jobs, `[{"kind":"cron","name":"/srv/run","when":"every 7 days","user":"root","last":null,"next":null,"digest":"#15"},`+
		`{"kind":"cron","name":"/srv/other","when":"@monthly","user":"root","last":null,"next":null,"digest":"#19"}]`)
	expectUnread(t, got, "2 lines of /etc/anacrontab: they do not have the form of a job")
}

func TestReadsAHugeTableInTime(t *testing.T) {
	t.Parallel()

	var table strings.Builder

	const lines = 100_000
	for i := range lines {
		table.WriteString("* * * * * run" + strconv.Itoa(i) + "\n")
	}

	started := time.Now()

	got := read(t, head+"\n@= jobs\nyes\n\n@> failed\n\n@> timers\n\n@> user ops\n"+table.String()+tail)
	if len(got.Jobs) != 20_000 {
		t.Errorf("%d jobs, want the first 20000", len(got.Jobs))
	}

	expectUnread(t, got, "some lines of the user ops: it has 100000 lines, and only the first 20000 are read")

	if spent := time.Since(started); spent > time.Minute {
		t.Errorf("it took %s", spent)
	}
}
