package probe_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	token        = "t0ken"
	onlyHost     = "dl.example"
	onlyPackages = "packages.example"
)

// The path of an address holds a token at some hosts of private packages, and its user and query do at others.
func TestShowsOnlyTheServerOfAnAddress(t *testing.T) {
	t.Parallel()

	for address, want := range map[string]string{
		"https://dl.example/t0ken/alpine/v3/aarch64":      onlyHost,
		"https://t0ken@dl.example/alpine":                 onlyHost,
		"https://me:t0ken@dl.example:8443/alpine":         "dl.example:8443",
		"https://me:t0/ken@dl.example/alpine":             "an address that is not shown",
		"https://dl.example/a?key=t0ken":                  onlyHost,
		"https://dl.example?key=t0ken":                    onlyHost,
		"https://[2001:db8::1]:80/t0ken":                  "[2001:db8::1]:80",
		"https://dl%2et0ken/a":                            "an address that is not shown",
		"/srv/packages/x86_64/APKINDEX.tar.gz":            "/srv/packages/x86_64",
		"https://dl.example/t0ken/x86_64/APKINDEX.tar.gz": onlyHost,
	} {
		got := read(t, head+"\n@= updates\n\n@> apk\nhttps://a.example/main\nhttps://b.example\n\n@> times\n"+
			"1798200334 /etc/apk/cache/APKINDEX.1.tar.gz\n\n@> list\nWARNING: opening "+address+": No such file\n"+tail)
		if missing := got.Updates.Missing; len(missing) != 1 || missing[0] != want {
			t.Errorf("%s: missing = %q, want %q", address, missing, want)
		}
	}
}

func TestShowsOnlyTheServerAndTheSuiteOfAnArchive(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ address, file, want string }{
		{"https://packages.example/priv/t0ken/any/dists/trixie/InRelease", "packages.example_priv_t0ken_any_dists_trixie_InRelease", "packages.example trixie"},
		{"https://me:t0ken@packages.example/any/dists/trixie/updates/InRelease", "packages.example_any_dists_trixie_updates_InRelease", "packages.example trixie/updates"},
		{"https://packages.example/t0ken/InRelease", "packages.example_t0ken_InRelease", onlyPackages},
		{"mirror+file:/etc/apt/mirrors.txt/t0ken/dists/noble/InRelease", "_etc_apt_mirrors.txt_t0ken_dists_noble_InRelease", "mirror+file noble"},
		{"s3://key:t0/ken@bucket/dists/noble/InRelease", "bucket_dists_noble_InRelease", "an address that is not shown noble"},
	} {
		got := read(t, apt(debianRelease+debianPackages+fmt.Sprintf("'%s' %s 0 \n", test.address, test.file), debianTime, debianFiles, "", ""))
		if missing := got.Updates.Missing; len(missing) != 1 || missing[0] != test.want {
			t.Errorf("%s: missing = %q, want %q", test.address, missing, test.want)
		}

		if text, err := json.Marshal(got); err != nil || strings.Contains(string(text), token) {
			t.Errorf("%s: a token is in the report: %s, %v", test.address, text, err)
		}
	}
}

func TestShowsOnlyTheServerInTheNameOfARepository(t *testing.T) {
	t.Parallel()

	// dnf makes the name of a repository from its address when somebody adds it by that.
	for id, want := range map[string]string{
		"packages.example_priv_t0ken_any": onlyPackages, "https___packages.example_t0ken": onlyPackages, "epel": "epel",
		"copr:copr.fedorainfracloud.org:me:it": "copr:copr.fedorainfracloud.org:me:it", "docker-ce-stable": "docker-ce-stable",
	} {
		got := read(t, head+"\n@= updates\n\n@> dnf\nlist baseos 1798200334\nmissing "+id+"\nwhole\n"+tail)
		if missing := got.Updates.Missing; len(missing) != 1 || missing[0] != want {
			t.Errorf("%s: missing = %q, want %q", id, missing, want)
		}
	}
}
