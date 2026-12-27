package hosts_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/umpty/fleetnote/internal/hosts"
)

func TestReadsTheList(t *testing.T) {
	t.Parallel()

	const list = `# servers
web1
ops@db1	backup=/srv/dumps  backup="/srv/my dumps" # nightly
ssh://ops@10.0.0.1:2222 site=example.org site=www.example.org

web1
`

	got, err := hosts.Read(strings.NewReader(list))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	want := []hosts.Host{
		{Name: "web1"},
		{Name: "ops@db1", Backups: []string{"/srv/dumps", "/srv/my dumps"}},
		{Name: "ssh://ops@10.0.0.1:2222", Sites: []string{"example.org", "www.example.org"}},
		{Name: "web1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Read = %+v, want %+v", got, want)
	}

	if unique := hosts.Unique(got); !reflect.DeepEqual(unique, want[:3]) {
		t.Errorf("Unique = %+v, want %+v", unique, want[:3])
	}
}

const firstLine = "line 1"

func TestRefusesWhatIsNoServer(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, list, message string
		want                error
	}{
		{"option", "web1\n-oProxyCommand=id", "line 2", hosts.ErrName},
		{"space in quotes", `"web 1"`, "web 1", hosts.ErrName},
		{"nothing in quotes", `""`, firstLine, hosts.ErrName},
		{"control character", "web\x1b1", `\x1b`, hosts.ErrName},
		{"other setting", "web1 port=22", "there are site=NAME", hosts.ErrSetting},
		{"command in a site", "web1 site=a;id", "a site is a name", hosts.ErrSetting},
		{"no value", "web1 site=", "site=", hosts.ErrSetting},
		{"no setting", "web1 web2", "web2", hosts.ErrSetting},
		{"control character in a value", "web1 backup=/a\x07", firstLine, hosts.ErrSetting},
		{"open quote", `web1 backup="/a`, firstLine, hosts.ErrQuote},
		{"size", strings.Repeat("web1\n", 300_000), "1 MiB", hosts.ErrSize},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := hosts.Read(strings.NewReader(test.list))
			if !errors.Is(err, test.want) || !strings.Contains(err.Error(), test.message) {
				t.Errorf("Read = %v, want %v with %q", err, test.want, test.message)
			}
		})
	}
}

type broken struct{}

var errBroken = errors.New("broken")

func (broken) Read([]byte) (int, error) { return 0, errBroken }

func TestReportsAListThatCannotBeRead(t *testing.T) {
	t.Parallel()

	if _, err := hosts.Read(broken{}); !errors.Is(err, errBroken) {
		t.Errorf("Read = %v, want %v", err, errBroken)
	}
}
