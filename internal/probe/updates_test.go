package probe_test

import (
	"testing"
)

const (
	debianRelease   = "'http://deb.debian.org/debian/dists/bookworm/InRelease' deb.debian.org_debian_dists_bookworm_InRelease 0 \n"
	securityRelease = "'http://security.debian.org/dists/bookworm-security/InRelease' security.debian.org_dists_bookworm-security_InRelease 0 \n"
	debianPackages  = "'http://deb.debian.org/debian/dists/bookworm/main/binary-arm64/Packages.xz' " +
		"deb.debian.org_debian_dists_bookworm_main_binary-arm64_Packages 0 \n"
	debianFiles = "deb.debian.org_debian_dists_bookworm_InRelease\ndeb.debian.org_debian_dists_bookworm_main_binary-arm64_Packages.lz4\n"
	debianTime  = "1798200000 /var/lib/apt/lists/deb.debian.org_debian_dists_bookworm_InRelease\n"
	offered     = "/var/lib/apt/lists/deb.debian.org_debian_dists_bookworm_InRelease main/binary-arm64/Packages\n"
)

func apt(sources, times, files, names, policy string) string {
	return head + "\n@= updates\n\n@> apt\n" + sources + "\n@> times\n" + times + "\n@> files\n" + files +
		"\n@> offered\n" + offered + "\n@> names\n" + names + "\n@> policy\n" + policy + tail
}

func TestReadsUpdatesOfApt(t *testing.T) {
	t.Parallel()

	got := read(t, apt(debianRelease+securityRelease+debianPackages, debianTime+
		"1798200334 /var/lib/apt/lists/security.debian.org_dists_bookworm-security_InRelease\n", debianFiles, "bash\ntzdata\nold\n", `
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
`))

	// The age is that of the list that was refreshed longest ago.
	equal(t, "updates", got.Updates, `{"manager":"apt","listed_at":"2026-12-25T12:00:00Z","security_known":true,"missing":[],"waiting":[`+
		`{"name":"bash","installed":"5.2.15-2","available":"5.2.15-9","security":true},`+
		`{"name":"tzdata","installed":"2024a","available":"2024b","security":false},`+
		`{"name":"old","installed":"1","available":"2","security":true}]}`)
	expectUnread(t, got)
}

// Somebody who changes the rights of the lists does not make them newer.
func TestDoesNotCallAListNewerThanTheLastTry(t *testing.T) {
	t.Parallel()

	got := read(t, apt(debianRelease, "1700000000 /var/lib/apt/lists/partial\n"+debianTime, debianFiles, "", ""))
	equal(t, "time", got.Updates.ListedAt, `"2023-11-14T22:13:20Z"`)
}

func TestNamesTheListsThatAreMissing(t *testing.T) {
	t.Parallel()

	const nothing = `"waiting":[]}`

	for _, test := range []struct {
		name, answer, want string
		unread             []string
	}{
		{
			"a source of apt", apt(debianRelease+securityRelease+debianPackages, debianTime, debianFiles, "", ""),
			`{"manager":"apt","listed_at":"2026-12-25T12:00:00Z","security_known":true,` +
				`"missing":["security.debian.org_dists_bookworm-security"],` + nothing,
			[]string{"list of packages security.debian.org_dists_bookworm-security: the server does not have it"},
		},
		{
			"the packages of a source", apt(debianRelease+debianPackages, debianTime, "deb.debian.org_debian_dists_bookworm_InRelease\n", "", ""),
			`{"manager":"apt","listed_at":"2026-12-25T12:00:00Z","security_known":true,` +
				`"missing":["deb.debian.org_debian_dists_bookworm_main_binary-arm64_Packages"],` + nothing,
			[]string{"list of packages deb.debian.org_debian_dists_bookworm_main_binary-arm64_Packages: the server does not have it"},
		},
		{
			"a repository of dnf", head + "\n@= updates\n\n@> dnf\nlist baseos 1798200334\nmissing appstream\nwhole\n" + tail,
			`{"manager":"dnf","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":["appstream"],` + nothing,
			[]string{"list of packages appstream: the server does not have it"},
		},
		{
			"a repository of dnf 5", head + "\n@= updates\n\n@> dnf5\n[{\"id\":\"fedora\"},{\"id\":\"updates\"}]\n\n@> times\n" +
				"1798200334 /var/cache/libdnf5/fedora-0123456789abcdef/repodata/primary.xml.zst\n\n@> all\n\n@> security\n\n@> installed\n" + tail,
			`{"manager":"dnf","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":["updates"],` + nothing,
			[]string{"list of packages updates: the server does not have it"},
		},
		{
			"a repository of apk", head + "\n@= updates\n\n@> apk\nhttps://a.example/main\n# https://no.example\nhttps://a.example/community\n\n@> times\n" +
				"1798200334 /etc/apk/cache/APKINDEX.1.tar.gz\n1700000000 /etc/apk/cache/APKINDEX.old.tar.gz\n\n@> list\n" +
				"WARNING: opening from cache https://a.example/community/x86_64/APKINDEX.tar.gz: No such file or directory\n" + tail,
			`{"manager":"apk","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":["https://a.example/community/x86_64"],` + nothing,
			[]string{"list of packages https://a.example/community/x86_64: the server does not have it"},
		},
		{
			"a repository of pacman", head + "\n@= updates\n\n@> pacman\ncore\nextra\nmine\n\n@> times\n1798200334 /var/lib/pacman/sync/core.db\n" +
				"1700000000 /var/lib/pacman/sync/mine.db\n\n@> list\n@. 1\n" + tail,
			`{"manager":"pacman","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":["extra"],` + nothing,
			[]string{"list of packages extra: the server does not have it"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, test.answer)
			equal(t, "updates", got.Updates, test.want)
			expectUnread(t, got, test.unread...)
		})
	}
}

func TestReadsUpdatesOfOtherManagers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, answer, want string }{
		{
			"dnf", `
@> dnf
list baseos 1798200334
list appstream 1798200000
advisories
package curl.x86_64 7.76.1-43.el9 7.76.1-44.el9 True
package kernel.x86_64 - 5.14.0-9.el9 False
noise
whole
`,
			`{"manager":"dnf","listed_at":"2026-12-25T12:00:00Z","security_known":true,"missing":[],"waiting":[` +
				`{"name":"curl.x86_64","installed":"7.76.1-43.el9","available":"7.76.1-44.el9","security":true},` +
				`{"name":"kernel.x86_64","available":"5.14.0-9.el9","security":false}]}`,
		},
		{
			"dnf 5", `
@> dnf5
[{"id":"a","name":"A"}]

@> times
1798200334 /var/cache/libdnf5/a-0123/repodata/x-primary.xml.gz
1798200334 /var/cache/libdnf5/a-0123/repodata/x-updateinfo.xml.gz

@> all
{"upgrades":[{"name":"curl","arch":"x86_64","evr":"8.21-2"},{"name":"vim","arch":"noarch","evr":"2:9.2-1"}]}
@. 100

@> security
{"upgrades":[{"name":"curl","arch":"x86_64","evr":"8.21-2"}]}
@. 100

@> installed
curl x86_64 0:8.21-1
vim noarch 2:9.1-1
`,
			`{"manager":"dnf","listed_at":"2026-12-25T12:05:34Z","security_known":true,"missing":[],"waiting":[` +
				`{"name":"curl.x86_64","installed":"8.21-1","available":"8.21-2","security":true},` +
				`{"name":"vim.noarch","installed":"2:9.1-1","available":"2:9.2-1","security":false}]}`,
		},
		{
			"apk", `
@> apk
https://a.example/main

@> times
1798200334 /etc/apk/cache/APKINDEX.1.tar.gz

@> list
busybox-binsh-1.38.0-r13 aarch64 {busybox} (GPL-2.0-only) [upgradable from: busybox-binsh-1.38.0-r9]
odd aarch64 {x} (y) [upgradable from: odd-1]
noise
`,
			`{"manager":"apk","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":[],"waiting":[` +
				`{"name":"busybox-binsh","installed":"1.38.0-r9","available":"1.38.0-r13","security":false},` +
				`{"name":"odd","available":"","security":false}]}`,
		},
		{
			"pacman", "\n@> pacman\nmine\n\n@> times\n1798200334 /var/lib/pacman/sync/mine.db\n\n@> list\nlinux 6.12.1-1 -> 6.12.2-1 [ignored]\nnoise\n",
			`{"manager":"pacman","listed_at":"2026-12-25T12:05:34Z","security_known":false,"missing":[],"waiting":[` +
				`{"name":"linux","installed":"6.12.1-1","available":"6.12.2-1","security":false}]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, head+"\n@= updates\n"+test.answer+tail)
			equal(t, "updates", got.Updates, test.want)
			expectUnread(t, got)
		})
	}
}

func TestDoesNotSayThatNothingWaitsWithoutALook(t *testing.T) {
	t.Parallel()

	const (
		noLists   = "updates: the server holds no list of packages"
		noSources = "updates: the server has no source of packages"
		noAnswer  = "updates: the package manager gave no answer"
	)

	for _, test := range []struct{ name, answer, want string }{
		{"apt without a list", apt(debianRelease, "", "", "", ""), noLists},
		{"apt without a source", apt("", debianTime, debianFiles, "", ""), noSources},
		{"apt with files only", apt("'file:/srv/x/InRelease' srv_x_InRelease 0\n", "", "", "", ""), noSources},
		{"apt with an error", head + "\n@= updates\n\n@> apt\n@. 100\n" + tail, "updates: it gave an error"},
		{
			"apt that lists nothing", head + "\n@= updates\n\n@> apt\n" + debianRelease + "\n@> times\n" + debianTime +
				"\n@> files\n\n@> offered\n\n@> names\n@. 100\n" + tail,
			"updates: it gave an error",
		},
		{
			"apt without a policy", head + "\n@= updates\n\n@> apt\n" + debianRelease + "\n@> times\n" + debianTime +
				"\n@> files\n\n@> offered\n\n@> names\nbash\n\n@> policy\n@. 124\n" + tail,
			"updates: it took too long",
		},
		{"apk without a list", head + "\n@= updates\n\n@> apk\nhttps://a.example\n\n@> times\n\n@> list\nWARNING: opening https://a.example/x\n" + tail, noLists},
		{"apk without a repository", head + "\n@= updates\n\n@> apk\n# none\n\n@> times\n1 x\n\n@> list\n" + tail, noSources},
		{"dnf with an error", head + "\n@= updates\n\n@> dnf\n@. 1\n" + tail, "updates: it gave an error"},
		{"dnf that stops", head + "\n@= updates\n\n@> dnf\nlist a 1798200334\n" + tail, noAnswer},
		{"dnf without a repository", head + "\n@= updates\n\n@> dnf\nwhole\n" + tail, noSources},
		{"dnf without a list", head + "\n@= updates\n\n@> dnf\nmissing a\nwhole\n" + tail, noLists},
		{"dnf 5 that says nonsense", head + "\n@= updates\n\n@> dnf5\n[]\n\n@> times\n\n@> all\n{\n\n@> security\n\n@> installed\n" + tail, noAnswer},
		{
			"dnf 5 without names", head + "\n@= updates\n\n@> dnf5\nx\n\n@> times\n\n@> all\n\n@> security\n\n@> installed\n" + tail,
			"updates: the package manager did not name its repositories",
		},
		{"pacman with an error", head + "\n@= updates\n\n@> pacman\ncore\n\n@> times\n1 core.db\n\n@> list\nerror\n@. 1\n" + tail, "updates: it gave an error"},
		{"another one", head + "\n@= updates\n" + tail, "updates: the package manager is not one of apt, dnf, apk and pacman"},
		{"an answer that is too large", head + "\n@= updates\n\n@> dnf\nwhole and more\n@. 0 10\n" + tail, "updates: it is too large"},
		{"an answer that broke off", head + "\n@= updates\n\n@> dnf\nwhole\n@!\n" + tail, "updates: the answer broke off"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, test.answer)
			equal(t, "updates", got.Updates, null)
			expectUnread(t, got, test.want)
		})
	}
}
