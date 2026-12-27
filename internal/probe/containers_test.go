package probe_test

import (
	"strings"
	"testing"
)

func TestReadsContainersOfDocker(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+`
@= containers

@> docker
/web|nginx:1.27|sha256:a|running|2026-12-20T10:00:00.123456789Z|healthy
/job|registry.example/job@sha256:b|sha256:b|exited|0001-01-01T00:00:00Z|
broken line

@> docker images
sha256:a|2025-01-02T03:04:05.5Z
sha256:b|1970-01-01T00:00:01Z

@= users
`+tail)

	equal(t, "containers", got.Containers, `[{"engine":"docker","owner":"root","name":"web","image":"nginx:1.27","state":"running","health":"healthy",`+
		`"image_built":"2025-01-02T03:04:05Z","started":"2026-12-20T10:00:00Z"},`+
		`{"engine":"docker","owner":"root","name":"job","image":"registry.example/job@sha256:b","state":"exited","image_built":null,"started":null}]`)
}

func TestReadsContainersOfPodman(t *testing.T) {
	t.Parallel()

	const shared, mine = "root /var/lib/containers/storage/overlay-containers", "web /home/web/.local/share/containers/storage/overlay-containers"

	got := read(t, rootHead+clock+`
@= containers

@> conmon
0 40000 aaa
1000 100 bbb
1000 100 ccc
noise

@> podman `+shared+`
[{"id":"aaa","image":"1","metadata":"{\"image-name\":\"docker.io/library/nginx:1\",\"name\":\"web\"}"},
{"id":"ccc","image":"1","metadata":"{\"image-name\":\"x\",\"name\":\"not mine\"}"},
{"id":"ddd","metadata":"{}"},{"id":"eee"}]

@> images `+shared+`
[{"id":"1","created":"2025-01-02T03:04:05.5Z"}]

@> volatile `+shared+`
@. 46

@> health /var/lib/containers/storage/overlay-containers/aaa
{"Status":"unhealthy"}

@= users

@> passwd
root:x:0:0::/root:/bin/sh
web:x:1000:1000::/home/web:/bin/sh

@> podman `+mine+`
[{"id":"bbb","image":"2","metadata":"{\"image-name\":\"job\",\"name\":\"job\"}"}]

@> images `+mine+`
nonsense
`+tail)

	equal(t, "containers", got.Containers, `[{"engine":"podman","owner":"root","name":"web","image":"docker.io/library/nginx:1","state":"running",`+
		`"health":"unhealthy","image_built":"2025-01-02T03:04:05Z","started":"2026-12-26T12:06:40Z"},`+
		`{"engine":"podman","owner":"root","name":"not mine","image":"x","state":"stopped","image_built":"2025-01-02T03:04:05Z","started":null},`+
		`{"engine":"podman","owner":"web","name":"job","image":"job","state":"running","image_built":null,"started":"2026-12-26T12:00:01Z"}]`)

	if len(got.Unread) == 0 || got.Unread[0].What != "age of the images of web" {
		t.Errorf("unread = %+v, want the images of web", got.Unread)
	}
}

// A container that runs is never missing without a word: its monitor stands among the processes.
func TestNamesAContainerThatNoFileTellsAbout(t *testing.T) {
	t.Parallel()

	const (
		shared = "root /var/lib/containers/storage/overlay-containers"
		users  = "\n@= users\n\n@> passwd\nroot:x:0:0::/root:/bin/sh\nweb:x:1000:1000::/home/web:/bin/sh\n@. 0\n"
		stored = `[{"id":"aaa","image":"1","metadata":"{\"image-name\":\"x\",\"name\":\"found\"}"},{"id":"bbb","metadata":"{}"}]`
	)

	got := read(t, rootHead+"\n@= containers\n\n@> conmon\n0 1 aaa / /\n0 1 bbb - -\n1000 1 ccc - -\n1000 2 - - -\n1000 3 - - -\n77 1 ddd - -\n"+
		"\n@> podman "+shared+"\n"+stored+"\n\n@> volatile "+shared+"\n"+stored+"\n"+users+tail)
	if len(got.Containers) != 1 || got.Containers[0].Name != "found" || got.Containers[0].State != "running" {
		t.Errorf("containers = %+v, want one that is there once", got.Containers)
	}

	unread := map[string]bool{}
	for _, one := range got.Unread {
		unread[one.What+": "+one.Why] = true
	}

	const why = ": none of its files that are looked at tells about it"
	for _, want := range []string{
		"1 running container of podman of root" + why, "3 running containers of podman of web" + why, "1 running container of podman of 77" + why,
		"age of the image of found: it lies in another storage",
	} {
		if !unread[want] {
			t.Errorf("unread = %+v, want %q", got.Unread, want)
		}
	}

	// Nothing that was found is not the same as none.
	got = read(t, rootHead+"\n@= containers\n\n@> conmon\n1000 1 ccc - -\n"+users+tail)
	equal(t, "containers", got.Containers, null)

	// An ordinary user is told once that those of others are closed.
	got = read(t, strings.Replace(head, "ops", "web", 1)+"\n@= containers\n\n@> conmon\n0 1 aaa - -\n1000 1 ccc - -\n\n@> containerd k8s.io\n"+users+tail)
	if len(got.Unread) < 3 || got.Unread[0].What != "containers of containerd in k8s.io" || got.Unread[1].What != "1 running container of podman of web" {
		t.Errorf("unread = %+v", got.Unread)
	}
}

// The same fault in several files of one storage is one line.
func TestSaysTheSameThingOnce(t *testing.T) {
	t.Parallel()

	const place = "web /home/web/.local/share/containers/storage/overlay-containers\n@. 45\n"

	got := read(t, rootHead+"\n@= containers\n\n@= users\n\n@> passwd\n@. 1\n\n@> podman "+place+"\n@> volatile "+place+tail)
	expectUnread(t, got, "containers of podman of web: a user made it lead to a file of somebody else", "users: it gave an error")
}

// Nothing may look like no containers when an engine that is there gave no answer.
func TestDoesNotCallAClosedEngineEmpty(t *testing.T) {
	t.Parallel()

	const podman = "podman root /var/lib/containers/storage/overlay-containers"

	for _, test := range []struct{ name, answer, containers, unread string }{
		{empty, "", "[]", ""},
		{"docker without containers", "\n@> docker\n", "[]", ""},
		{"docker for others", "\n@> docker closed\n@. 44\n", null, "containers of docker: it needs root or the group docker"},
		{"docker without a program", "\n@> docker missing\n", null, "containers of docker: the server has no docker command that leaves nothing behind"},
		{"docker stopped", "\n@> docker stopped\n", null, "containers of docker: its service does not run, and a question could start it"},
		{"docker with an error", "\n@> docker\n@. 1\n", null, "containers of docker: it gave no answer"},
		{"docker too slow", "\n@> docker\n@. 124\n", null, "containers of docker: it gave no answer"},
		{"docker of a user", "\n@> docker rootless\n", "[]", "containers of docker: some of it runs without root, for one user only"},
		{"podman closed", "\n@> " + podman + "\n@. 44\n", null, "containers of podman of root: it was refused, also to root"},
		{"podman without sense", "\n@> " + podman + "\n{\n", null, "containers of podman of root: it makes no sense"},
		{"podman without containers", "\n@> " + podman + "\n@. 46\n", "[]", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, rootHead+"\n@= containers\n"+test.answer+"\n@= users\n\n@> passwd\n@. 1\n"+tail)
			equal(t, "containers", got.Containers, test.containers)

			want := []string{test.unread, "users: it gave an error"}
			if test.unread == "" {
				want = want[1:]
			}

			expectUnread(t, got, want...)
		})
	}

	got := read(t, head+"\n@= containers\n\n@= users\n"+tail)
	equal(t, "containers", got.Containers, "[]")

	if len(got.Unread) == 0 || got.Unread[0].What != "containers of podman of other users" {
		t.Errorf("unread = %+v, want what an ordinary user cannot see", got.Unread)
	}
}
