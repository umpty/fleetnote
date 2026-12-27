package probe_test

import (
	"strings"
	"testing"
)

const (
	clock = "\n@= clock\n1798372805\n1798286400\n\n@> uptime\n86405.12 1.0\n"
	tail  = "\n@= end\n"
)

func TestDecidesAboutARestart(t *testing.T) {
	t.Parallel()

	system := func(release, build string) string {
		return "\n@= login\n0\nroot\n\n@= system\nLinux\n" + release + "\n" + build + "\nx86_64\n"
	}

	const debian = "#1 SMP PREEMPT_DYNAMIC Debian 6.1.119-1 (2024-11-22)"

	for _, test := range []struct{ name, system, answer, want string }{
		{
			empty, system("6.1.0-28-amd64", debian),
			"\n@> kernels\ninstalled linux-image-6.1.0-28-amd64 6.1.119-1\ninstalled linux-image-amd64 6.1.119-1\n" +
				"config-files linux-image-6.1.0-30-amd64 6.1.124-1\ninstalled linux-image-6.1.0-9-amd64 6.1.27-1\n",
			`{"needed":false,"reasons":[]}`,
		},
		{
			"newer kernel", system("6.1.0-9-amd64", debian),
			"\n@> kernels\ninstalled linux-image-6.1.0-9-amd64 6.1.119-1\ninstalled linux-image-6.1.0-28-amd64 6.1.119-1\n",
			`{"needed":true,"reasons":["kernel 6.1.0-28-amd64 is installed and 6.1.0-9-amd64 is running"]}`,
		},
		{
			"kernel of another kind", system("6.1.0-28-amd64", debian),
			"\n@> kernels\ninstalled linux-image-6.1.0-28-amd64 6.1.119-1\ninstalled linux-image-6.1.0-30-cloud-amd64 6.1.124-1\n",
			`{"needed":false,"reasons":[]}`,
		},
		{
			"same name, newer build", system("6.1.0-28-amd64", debian),
			"\n@> kernels\ninstalled linux-image-6.1.0-28-amd64 6.1.120-1\n",
			`{"needed":true,"reasons":["kernel 6.1.120-1 is installed and an older build is running"]}`,
		},
		{
			"asked for", system("6.8.0-51-generic", "#52-Ubuntu SMP"),
			"required\n\n@> packages\nlibc6\nlinux-base\n\n@> kernels\ninstalled linux-image-6.8.0-51-generic 6.8.0-51.52\n",
			`{"needed":true,"reasons":["the system asks for it, because of libc6, linux-base"]}`,
		},
		{
			"kernel is gone", system("6.12.1-arch1-1", "#1"), "\n@> modules\n6.12.2-arch1-2\n",
			`{"needed":true,"reasons":["the running kernel 6.12.1-arch1-1 is no longer installed"]}`,
		},
		{
			"Alpine", system("6.12.5-0-lts", "#1"), "\n@> modules\n6.12.5-0-lts\n6.12.13-0-lts\n6.18.1-0-virt\n",
			`{"needed":true,"reasons":["kernel 6.12.13-0-lts is installed and 6.12.5-0-lts is running"]}`,
		},
		{
			"newer kernel of rpm", system("5.14.0-503.11.1.el9_5.x86_64", "#1"),
			"\n@> modules\n5.14.0-503.11.1.el9_5.x86_64\n5.14.0-570.12.1.el9_6.x86_64\n",
			`{"needed":true,"reasons":["kernel 5.14.0-570.12.1.el9_6.x86_64 is installed and 5.14.0-503.11.1.el9_5.x86_64 is running"]}`,
		},
		{
			"kernel from outside", system("6.10.11-provider", "#1"), "\n@> modules\n5.14.0-503.11.1.el9_5.x86_64\n", "null",
		},
		{
			"packages of rpm", system("5.14.0-1.el9.x86_64", "#1"),
			"\n@> modules\n5.14.0-1.el9.x86_64\n\n@> since\n1798290000 systemd 252-1.x86_64\n1798200000 glibc 2.34-1.x86_64\nnoise\n",
			`{"needed":true,"reasons":["systemd 252-1.x86_64 was installed after the start"]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			equal(t, "restart", read(t, test.system+clock+"\n@= restart\n"+test.answer+tail).Restart, test.want)
		})
	}
}

func TestDoesNotDecideWithoutTheListOfKernels(t *testing.T) {
	t.Parallel()

	got := read(t, head+clock+"\n@= restart\n\n@> modules\n6.12.1\n\n@> kernels\n@. 124\n"+tail)
	equal(t, "restart", got.Restart, null)
	expectUnread(t, got, "restart: it took too long")

	got = read(t, head+clock+"\n@= restart\n\n@> modules\n6.12.1\n\n@> kernels\n@. 1\n"+tail)
	equal(t, "restart", got.Restart, `{"needed":false,"reasons":[]}`)
}

func TestDoesNotDecideAboutTheRestartOfAContainer(t *testing.T) {
	t.Parallel()

	container := head + "\n@> container\nlxc\n"

	got := read(t, container+"\n@= restart\n\n@> modules\n1.0-lts\n"+tail)
	equal(t, "restart", got.Restart, null)
	expectUnread(t, got, "restart: a container runs the kernel of its host")

	equal(t, "restart", read(t, container+"\n@= restart\nrequired\n"+tail).Restart, `{"needed":true,"reasons":["the system asks for it"]}`)
	expectUnread(t, read(t, head+"\n@= restart\n"+tail), "restart: the running kernel is not one that is installed here")
}

func TestReadsPorts(t *testing.T) {
	t.Parallel()

	const list = `
tcp 00000000:0016 0 11
tcp6 00000000000000000000000000000000:0016 0 12
tcp 0100007F:1F90 33 13
tcp6 00000000000000000000000001000000:1F90 33 14
tcp6 B80D0120000000000000000001000000:01BB 0 15
udp 3500007F:0035 101 16
udp 0100000A:C350 0 17
broken
tcp x:0016 0 18
tcp 00000000:zz 0 19
tcp 000000:0016 0 20
`

	still := strings.ReplaceAll(list, "udp 0100000A:C350 0 17\n", "")
	got := read(t, head+"\n@= ports\n"+list+"\n@> programs\n11 7 sshd\n12 7 sshd\n13 9 python3\n\n@= users\n\n@> passwd\nroot:x:0:0::/:/bin/sh\ntoor:x:0:0::/:/bin/sh\nwww-data:x:33:33::/:/bin/false\n\n@= still\n"+still+tail)

	equal(t, "ports", got.Ports, `[{"protocol":"tcp","port":22,"addresses":["0.0.0.0","::"],"open":true,"program":"sshd","user":"root"},`+
		`{"protocol":"udp","port":53,"addresses":["127.0.0.53"],"open":false},`+
		`{"protocol":"tcp","port":443,"addresses":["2001:db8::1"],"open":true,"user":"root"},`+
		`{"protocol":"tcp","port":8080,"addresses":["127.0.0.1","::1"],"open":false,"program":"python3","user":"www-data"}]`)
	expectUnread(t, got, "programs behind some ports: it needs root", "users from other places than the files: the answer broke off",
		"groups: the answer broke off", "passwords and rules for sudo: it needs root", "settings of the SSH server: it needs root")
}

func TestReadsPortsInTheOtherByteOrder(t *testing.T) {
	t.Parallel()

	const list = "\ntcp 7F000001:0016 0 11\n"

	got := read(t, "\n@= login\n0\nroot\n\n@= system\nLinux\n6\n#1\ns390x\n\n@= ports\n"+list+"\n@= still\n"+list+tail)
	equal(t, "ports", got.Ports, `[{"protocol":"tcp","port":22,"addresses":["127.0.0.1"],"open":false}]`)
	expectUnread(t, got, "programs behind some ports: the system does not tell")
}

const null = "null"

func TestReadsBackups(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@= jobs

@> timers
Id=restic.timer
Triggers=restic.service
ActiveState=active

Id=borgmatic.timer
Triggers=borgmatic.service
ActiveState=active

Id=my-backup.timer
Triggers=my-backup.service
ActiveState=active

Id=dpkg-db-backup.timer
Triggers=dpkg-db-backup.service
ActiveState=active

Id=other.timer
Triggers=other.service
ActiveState=active

@> services
Id=restic.service
Result=success
ExecMainExitTimestamp=Sun 2026-12-27 00:00:09 UTC

Id=borgmatic.service
Result=exit-code
ExecMainExitTimestamp=Sun 2026-12-27 00:00:09 UTC

Id=my-backup.service
Result=success
ExecMainExitTimestamp=

@= backups

@> path /good
1798372800 10 3

@> path /half
1798372800 10 3
@. 1

@> path /empty file
1798372800 0 1

@> path /none

@> path /missing
@. 46

@> path /closed
@. 44

@> path /slow
@. 124

@> other
`+tail)

	equal(t, "backups", got.Backups, `[{"name":"restic.timer","last":"2026-12-27T00:00:09Z","failed":false},`+
		`{"name":"borgmatic.timer","last":null,"failed":true,"note":"the last run failed"},`+
		`{"name":"my-backup.timer","last":null,"failed":false,"note":"it has not run since the start"},`+
		`{"name":"/good","last":"2026-12-27T12:00:00Z","failed":false},`+
		`{"name":"/half","last":"2026-12-27T12:00:00Z","failed":false},`+
		`{"name":"/empty file","last":"2026-12-27T12:00:00Z","failed":true,"note":"the newest file is empty"},`+
		`{"name":"/none","last":null,"failed":true,"note":"there is no file in it"},`+
		`{"name":"/missing","last":null,"failed":true,"note":"there is nothing at this path"},`+
		`{"name":"/closed","last":null,"failed":false},{"name":"/slow","last":null,"failed":false}]`)
	expectUnread(t, got, "failed services: neither systemd nor OpenRC runs here", "backup /half: a part of it needs root", "backup /closed: it needs root", "backup /slow: it took too long")
}
