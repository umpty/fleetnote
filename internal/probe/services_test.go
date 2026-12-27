package probe_test

import (
	"strings"
	"testing"
)

const (
	clock = "\n@= clock\n1798372805\n1798286400\n\n@> uptime\n86405.12 1.0\n"
	tail  = "\n@= end\n"
)

func TestReadsUpdatesOfApt(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@= updates

@> apt
1798200334
1798200000

@> policy
bash:
  Installed: 5.2.15-2
  Candidate: 5.2.15-9
  Version table:
     5.2.15-9 500
        500 http://deb.debian.org/debian bookworm-updates/main arm64 Packages
     5.2.15-3 500
        500 http://deb.debian.org/debian-security bookworm-security/main arm64 Packages
 *** 5.2.15-2 100
        100 /var/lib/dpkg/status
tzdata:
  Installed: 2024a
  Candidate: 2024b
  Version table:
     2024b 500 (phased 20%)
        500 http://deb.debian.org/debian bookworm/main arm64 Packages
 *** 2024a 500
        500 http://deb.debian.org/debian-security bookworm-security/main arm64 Packages
        100 /var/lib/dpkg/status
old:
  Installed: 1
  Candidate: 2
  Version table:
     2 500
        500 http://security.debian.org/debian-security buster/updates/main arm64 Packages
 *** 1 100
`+tail)

	equal(t, "updates", got.Updates, `{"manager":"apt","listed_at":"2026-12-25T12:05:34Z","security_known":true,"waiting":[`+
		`{"name":"bash","installed":"5.2.15-2","available":"5.2.15-9","security":true},`+
		`{"name":"tzdata","installed":"2024a","available":"2024b","security":false},`+
		`{"name":"old","installed":"1","available":"2","security":true}]}`)
}

func TestReadsUpdatesOfOtherManagers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, answer, want string }{
		{
			"dnf", `
@> dnf
1798200334 /var/cache/dnf/a/repodata/x-primary.xml.gz

@> packages
advisories
package curl.x86_64 7.76.1-43.el9 7.76.1-44.el9 True
package kernel.x86_64 - 5.14.0-9.el9 False
noise
`,
			`{"manager":"dnf","listed_at":"2026-12-25T12:05:34Z","security_known":true,"waiting":[` +
				`{"name":"curl.x86_64","installed":"7.76.1-43.el9","available":"7.76.1-44.el9","security":true},` +
				`{"name":"kernel.x86_64","available":"5.14.0-9.el9","security":false}]}`,
		},
		{
			"dnf 5", `
@> dnf5
1798200334 /var/cache/libdnf5/a/repodata/x-primary.xml.zst
/var/cache/libdnf5/a/repodata/x-updateinfo.xml.zst

@> all
{"upgrades":[{"name":"curl","arch":"x86_64","evr":"8.21-2"},{"name":"vim","arch":"noarch","evr":"2:9.2-1"}]}

@> security
{"upgrades":[{"name":"curl","arch":"x86_64","evr":"8.21-2"}]}

@> installed
curl x86_64 0:8.21-1
vim noarch 2:9.1-1
`,
			`{"manager":"dnf","listed_at":"2026-12-25T12:05:34Z","security_known":true,"waiting":[` +
				`{"name":"curl.x86_64","installed":"8.21-1","available":"8.21-2","security":true},` +
				`{"name":"vim.noarch","installed":"2:9.1-1","available":"2:9.2-1","security":false}]}`,
		},
		{
			"apk", `
@> apk
1798200334

@> list
busybox-binsh-1.38.0-r13 aarch64 {busybox} (GPL-2.0-only) [upgradable from: busybox-binsh-1.38.0-r9]
odd aarch64 {x} (y) [upgradable from: odd-1]
noise
`,
			`{"manager":"apk","listed_at":"2026-12-25T12:05:34Z","security_known":false,"waiting":[` +
				`{"name":"busybox-binsh","installed":"1.38.0-r9","available":"1.38.0-r13","security":false},` +
				`{"name":"odd","available":"","security":false}]}`,
		},
		{
			"pacman", "\n@> pacman\n\n@> list\nlinux 6.12.1-1 -> 6.12.2-1 [ignored]\nnoise\n",
			`{"manager":"pacman","listed_at":null,"security_known":false,"waiting":[` +
				`{"name":"linux","installed":"6.12.1-1","available":"6.12.2-1","security":false}]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			equal(t, "updates", read(t, head+"\n@= updates\n"+test.answer+tail).Updates, test.want)
		})
	}
}

func TestDoesNotCallAListThatIsMissingEmpty(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, answer, want string }{
		{"apt", "\n@> apt\n\n@! updates lists\n", "the server holds no list of packages"},
		{"apk", "\n@> apk\n\n@> list\nWARNING: opening from cache https://x: No such file\n", "the server holds no list of packages"},
		{"an error", "\n@> dnf\n\n@> packages\n\n@! updates 1\n", "the package manager gave no answer"},
		{"another one", "", "the package manager is not one of apt, dnf, apk and pacman"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= updates\n"+test.answer+tail)
			equal(t, "updates", got.Updates, null)
			equal(t, "unread", got.Unread, `[{"what":"updates","why":"`+test.want+`"}]`)
		})
	}
}

func TestDecidesAboutARestart(t *testing.T) {
	t.Parallel()

	system := func(release, build string) string {
		return "\n@= login\n0\nroot\n\n@= system\nLinux\n" + release + "\n" + build + "\nx86_64\n"
	}

	const debian = "#1 SMP PREEMPT_DYNAMIC Debian 6.1.119-1 (2024-11-22)"

	for _, test := range []struct{ name, system, answer, want string }{
		{
			"nothing", system("6.1.0-28-amd64", debian),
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

func TestDoesNotDecideAboutTheRestartOfAContainer(t *testing.T) {
	t.Parallel()

	container := head + "\n@> container\nlxc\n"

	got := read(t, container+"\n@= restart\n\n@> modules\n1.0-lts\n"+tail)
	equal(t, "restart", got.Restart, null)
	equal(t, "unread", got.Unread, `[{"what":"restart","why":"a container runs the kernel of its host"}]`)

	equal(t, "restart", read(t, container+"\n@= restart\nrequired\n"+tail).Restart, `{"needed":true,"reasons":["the system asks for it"]}`)
	equal(t, "unread", read(t, head+"\n@= restart\n"+tail).Unread, `[{"what":"restart","why":"the running kernel is not one that is installed here"}]`)
}

func TestReadsJobs(t *testing.T) {
	t.Parallel()

	got := read(t, head+clock+`
@= jobs

@> failed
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

@> folder daily
logrotate
`+tail)

	equal(t, "failed", got.FailedUnits, `[{"name":"broken.service","description":"Broken by design","result":"exit-code",`+
		`"since":"2026-12-26T23:58:09Z"},{"name":"other.service","since":null}]`)
	equal(t, "jobs", got.Jobs, `[{"kind":"timer","name":"clean.timer","last":null,"next":"2026-12-27T13:00:00Z"},`+
		`{"kind":"timer","name":"restic.timer","last":"2026-12-27T00:00:06Z","next":"2026-12-28T00:00:00Z","result":"ok"},`+
		`{"kind":"timer","name":"broken.timer","last":null,"next":null,"result":"failed"},`+
		`{"kind":"cron","name":"logrotate","when":"daily","user":"root","last":null,"next":null}]`)
}

func TestReadsOpenRC(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= jobs\n\n@> openrc\nnginx\n\n@! crontab /etc/cron.d/x\n\n@! crontabs closed\n\n@! jobs 124\n"+tail)
	equal(t, "failed", got.FailedUnits, `[{"name":"nginx","since":null}]`)
	equal(t, "unread", got.Unread, `[{"what":"crontab /etc/cron.d/x","why":"it needs root"},`+
		`{"what":"crontabs of other users","why":"it needs root"},{"what":"timers","why":"systemd gave no answer"}]`)
}

const (
	mysql   = "mysql"
	unnamed = "a command"
)

func TestShowsNoArgumentOfAJob(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ line, want string }{
		{"5 4 * * * PGPASSWORD=secret pg_dump -U x db > /srv/x.sql", "pg_dump"},
		{"@daily fetch -u me:secret https://example.org", "fetch"},
		{"* * * * * cd /srv/app && TOKEN='a; secret' ./run.sh --key=secret 2>&1 | logger -t x", "./run.sh, logger"},
		{"* * * * * mysql -p'x;secret' db", mysql},
		{`* * * * * mysql -p"x|secret" db`, mysql},
		{`* * * * * mysql -px\;secret db`, mysql},
		{`* * * * * mysql -p"x\"; secret" db`, mysql},
		{"* * * * * run %secret", "run"},
		{"* * * * * 'secret' x", unnamed},
		{"* * * * * $(secret) x", unnamed},
		{"* * * * * echo `secret`", unnamed},
		{`* * * * * echo "secret`, unnamed},
		{"* * * * * https://me:secret@example.org", unnamed},
		{"* * * * * test -x /usr/bin/a || { /usr/bin/b; }", "/usr/bin/b"},
		{"* * * * * run &>/dev/null & other", "run, other"},
	} {
		t.Run(test.line, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= jobs\n\n@> user ops\n"+test.line+"\n"+tail)
			if len(got.Jobs) != 1 || got.Jobs[0].Name != test.want || got.Jobs[0].User != "ops" {
				t.Errorf("jobs = %+v, want %q", got.Jobs, test.want)
			}
		})
	}
}

func TestReadsTheTableOfTheSystem(t *testing.T) {
	t.Parallel()

	got := read(t, head+"\n@= jobs\n\n@> table /etc/crontab\n# x\nSHELL=/bin/sh\nPATH = /bin\n"+
		"17 *\t* * *\troot\tcd / && run-parts --report /etc/cron.hourly\n5 1 * * 7  web  /srv/run\n@reboot web x\n1 2 3\n"+tail)
	equal(t, "jobs", got.Jobs, `[{"kind":"cron","name":"/srv/run","when":"5 1 * * 7","user":"web","last":null,"next":null},`+
		`{"kind":"cron","name":"x","when":"@reboot","user":"web","last":null,"next":null}]`)
}

func TestReadsContainers(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@= containers

@> docker
/web|nginx:1.27|sha256:a|running|2026-12-20T10:00:00.123456789Z|healthy
/job|registry.example/job@sha256:b|sha256:b|exited|0001-01-01T00:00:00Z|
broken line

@> docker images
sha256:a|2025-01-02T03:04:05.5Z
sha256:b|1970-01-01T00:00:01Z

@! podman closed
`+tail)

	equal(t, "containers", got.Containers, `[{"engine":"docker","name":"web","image":"nginx:1.27","state":"running","health":"healthy",`+
		`"image_built":"2025-01-02T03:04:05Z","started":"2026-12-20T10:00:00Z"},`+
		`{"engine":"docker","name":"job","image":"registry.example/job@sha256:b","state":"exited","image_built":null,"started":null}]`)
	equal(t, "unread", got.Unread, `[{"what":"containers of podman of other users","why":"it needs root"}]`)
}

func TestDoesNotCallAClosedEngineEmpty(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ note, containers, why string }{
		{"docker closed", null, "it needs root or the group docker"},
		{"docker client", null, "the server has no docker command"},
		{"docker 1", null, "it gave no answer"},
		{"podman users", null, "it tells each user only about its own"},
	} {
		t.Run(test.note, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= containers\n\n@! "+test.note+"\n"+tail)
			equal(t, "containers", got.Containers, test.containers)

			if len(got.Unread) != 1 || got.Unread[0].Why != test.why {
				t.Errorf("unread = %+v, want %q", got.Unread, test.why)
			}
		})
	}

	equal(t, "containers", read(t, head+"\n@= containers\n"+tail).Containers, "[]")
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
	got := read(t, head+"\n@= ports\n"+list+"\n@> programs\n11 sshd\n12 sshd\n13 python3\n\n@> names\n0 root\n33 www-data\n\n@= still\n"+still+tail)

	equal(t, "ports", got.Ports, `[{"protocol":"tcp","port":22,"addresses":["0.0.0.0","::"],"open":true,"program":"sshd","user":"root"},`+
		`{"protocol":"udp","port":53,"addresses":["127.0.0.53"],"open":false},`+
		`{"protocol":"tcp","port":443,"addresses":["2001:db8::1"],"open":true,"user":"root"},`+
		`{"protocol":"tcp","port":8080,"addresses":["127.0.0.1","::1"],"open":false,"program":"python3","user":"www-data"}]`)
	equal(t, "unread", got.Unread, `[{"what":"programs behind some ports","why":"it needs root"}]`)
}

func TestReadsPortsInTheOtherByteOrder(t *testing.T) {
	t.Parallel()

	const list = "\ntcp 7F000001:0016 0 11\n"

	got := read(t, "\n@= login\n0\nroot\n\n@= system\nLinux\n6\n#1\ns390x\n\n@= ports\n"+list+"\n@= still\n"+list+tail)
	equal(t, "ports", got.Ports, `[{"protocol":"tcp","port":22,"addresses":["127.0.0.1"],"open":false}]`)
	equal(t, "unread", got.Unread, `[{"what":"programs behind some ports","why":"the system does not tell"}]`)
}

const null = "null"

const ed25519 = "AAAAC3NzaC1lZDI1NTE5AAAAIM0Rgt1WXmRVekLKnz11Kf6/2UuVwoajqJ1X+W3pP7hA"

func TestReadsUsersAsRoot(t *testing.T) {
	t.Parallel()

	got := read(t, "\n@= login\n0\nroot\n\n@= system\nLinux\n6\n#1\nx86_64\n"+clock+`
@= users
root:0:0:/root:/bin/bash
boss:1000:1000:/home/boss:/bin/bash
group:1001:27:/home/group:/bin/bash
ruled:1002:1002:/home/ruled:/bin/zsh
plain:1003:1003:/home/plain:/bin/sh
broken

@> groups
sudo:27:boss,other

@> passwords
root:set:
boss:locked:20000
group:none:20815
ruled:set:20814

@> sudoers
root
ruled

@> sshd
PermitRootLogin

@> sshd
permitrootlogin no

@> keys boss
# a comment
ssh-ed25519 `+ed25519+` boss@laptop
from="10.0.0.1",command="echo \" ssh-rsa AAAA secret" ssh-ed25519 `+ed25519+` second key
cert-authority ssh-ed25519 `+ed25519+`
ssh-ed25519 !!! broken
ssh-ed25519
nonsense
`+tail)

	const key = `"fingerprint":"SHA256:rmIJbcH2n6N9oI85lOkUzGtovL/iKfp5vS0B4b3MCUY"`

	equal(t, "users", got.Users, `[{"name":"root","id":0,"shell":"/bin/bash","admin":"root","password":"set","expired":false,"keys":[]},`+
		`{"name":"boss","id":1000,"shell":"/bin/bash","admin":"group sudo","password":"locked","expired":true,"keys":[`+
		`{"kind":"ssh-ed25519",`+key+`,"comment":"boss@laptop"},{"kind":"ssh-ed25519",`+key+`,"comment":"second key"},`+
		`{"kind":"authority ssh-ed25519",`+key+`}]},`+
		`{"name":"group","id":1001,"shell":"/bin/bash","admin":"group sudo","password":"none","expired":false,"keys":[]},`+
		`{"name":"ruled","id":1002,"shell":"/bin/zsh","admin":"sudo","password":"set","expired":true,"keys":[]},`+
		`{"name":"plain","id":1003,"shell":"/bin/sh","expired":false,"keys":[]}]`)
	equal(t, "unread", got.Unread, `[{"what":"settings of the SSH server","why":"sshd gave no answer"}]`)
}

func TestSaysWhatAnOrdinaryUserCannotSee(t *testing.T) {
	t.Parallel()

	got := read(t, head+`
@= users
root:0:0:/root:/bin/bash
a:1:1:/a:/bin/sh
b:2:2:/b:/bin/sh
c:3:3:/c:/bin/sh
d:4:4:/d:/bin/sh
e:5:5:/e:/bin/sh

@> sshd
permitrootlogin prohibit-password
passwordauthentication no
kbdinteractiveauthentication yes
authorizedkeysfile %h/.ssh/authorized_keys .ssh/authorized_keys2 /etc/keys/%u
authorizedkeyscommand /usr/bin/ask --token secret

@! keys root

@! keys a

@! keys b

@! keys c

@! keys d

@! keys e
`+tail)

	if got.Users[0].Keys != nil {
		t.Errorf("keys of root = %+v, want not known", got.Users[0].Keys)
	}

	equal(t, "ssh", got.SSH, `{"passwords":true,"root":"prohibit-password"}`)
	equal(t, "unread", got.Unread, `[{"what":"keys of root, a, b, c, d and others","why":"it needs root"},`+
		`{"what":"passwords and rules for sudo","why":"it needs root"},`+
		`{"what":"keys in /etc/keys/%u","why":"only .ssh in the home of each user is looked at"},`+
		`{"what":"keys from /usr/bin/ask","why":"only .ssh in the home of each user is looked at"}]`)
}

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
1798372800 10
3
whole

@> path /half
1798372800 10
3
closed

@> path /empty file
1798372800 0
1

@> path /none
whole
0

@> path /missing
missing

@> path /closed
closed

@> path /slow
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
	equal(t, "unread", got.Unread, `[{"what":"failed services","why":"neither systemd nor OpenRC runs here"},`+
		`{"what":"backup /half","why":"a part of it needs root or took too long"},`+
		`{"what":"backup /closed","why":"it needs root"},{"what":"backup /slow","why":"it gave no answer in time"}]`)
}
