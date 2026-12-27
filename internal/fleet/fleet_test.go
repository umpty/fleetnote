package fleet_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/fleet"
	"github.com/umpty/fleetnote/internal/hosts"
	"github.com/umpty/fleetnote/internal/remote"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
)

const web1 = "web1"

// crew has a program in the place of ssh, which answers with a file named after the server.
func crew(t *testing.T, folder string, kept store.Store) *fleet.Fleet {
	t.Helper()

	// A child of another test that starts during the write would hold the file open, and then it cannot run.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	program := filepath.Join(folder, "ssh")
	write(t, program, `#!/bin/sh
for name; do
  if [ "$name" = -G ]; then echo proxyjump hop; exit; fi
  if [ -e "`+folder+`/$name" ]; then
    read -r mark
    sed "s/^@/${mark#mark=}/" "`+folder+`/$name"
    exec cat > /dev/null
  fi
done
if [ -e "`+folder+`/message" ]; then cat "`+folder+`/message" >&2; fi
exit 255
`)

	if err := os.Chmod(program, 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatalf("chmod: %v", err)
	}

	return &fleet.Fleet{
		Client: remote.Client{Program: program, Timeout: time.Minute}, Parallel: 2, Thinking: time.Minute, Kept: kept,
		Read: func(int) {}, Show: func(*server.Server) error { return nil },
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { //nolint:gosec // every path is in the folder of a test
		t.Fatalf("write: %v", err)
	}
}

func answer(user, system string) string {
	return "\n@= login\n1000\n" + user + "\n\n@. 0 0\n\n@= system\nLinux\n6\n#1\nx86_64\nlab\n\n@. 0 0\n\n@> release\nPRETTY_NAME=" + system +
		"\n\n@. 0 0\n\n@= end\n"
}

func look(t *testing.T, crew *fleet.Fleet, names ...string) []*server.Server {
	t.Helper()

	all := make([]hosts.Host, len(names))
	for i, name := range names {
		all[i].Name = name
	}

	found, err := crew.Look(t.Context(), all)
	if err != nil {
		t.Fatalf("Look: %v", err)
	}

	return found
}

func TestComparesWithTheLastCompleteAnswer(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	kept := store.New(filepath.Join(folder, "answers"), "")
	crew := crew(t, folder, kept)
	read := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(folder, web1)

	remember := func(at time.Time) {
		if err := fleet.Remember(look(t, crew, web1), kept, at); err != nil {
			t.Fatalf("Remember: %v", err)
		}
	}

	write(t, path, answer("ops", "one"))
	remember(read)
	write(t, path, strings.TrimSuffix(answer("ops", "two"), "\n@= end\n"))
	remember(read.AddDate(0, 0, 1))

	write(t, path, answer("ops", "two"))
	expect(t, look(t, crew, web1)[0], "2026-12-01", "it runs two instead of one", "")
	write(t, path, answer("root", "two"))
	expect(t, look(t, crew, web1)[0], "", "", "changes since 2026-12-01: it was read as ops then")

	if err := os.Remove(path); err != nil {
		t.Fatalf("remove: %v", err)
	}

	expect(t, look(t, crew, web1)[0], "2026-12-01", "", "")
}

// Whatever one server answers, the report about the others is made.
func TestOneServerDoesNotSpoilTheOthers(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	const bad, good, slow = "bad", "good", "slow"

	names := []string{bad, good, slow}

	for _, name := range names {
		write(t, filepath.Join(folder, name), answer("ops", name))
	}

	crew := crew(t, folder, store.New(filepath.Join(folder, "answers"), ""))
	crew.Client.Timeout, crew.Thinking = 5*time.Second, time.Second
	stop := make(chan struct{})

	defer close(stop)

	crew.Show = func(one *server.Server) error {
		switch one.Name {
		case bad:
			one.Name = names[len(one.Name)*len(names)]
		case slow:
			<-stop
		}

		return nil
	}

	found := look(t, crew, names...)

	const fault = "its answer brought out a mistake in fleetnote: "

	if !strings.HasPrefix(found[0].Failure, fault) || found[0].Reached || found[0].Name != bad {
		t.Errorf("bad = %+v, want a failure that starts with %q", found[0], fault)
	}

	if !found[1].Complete {
		t.Errorf("good = %+v, want a complete answer", found[1])
	}

	if found[2].Failure != "its answer took too long to read" || found[2].Name != slow {
		t.Errorf("slow = %+v, want that it took too long", found[2])
	}
}

func openFiles(t *testing.T) int {
	t.Helper()

	files, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("the open files cannot be counted: %v", err)
	}

	return len(files)
}

// Whatever a server answers, and also when it stops halfway or never ends, nothing stays open behind it.
//
//nolint:paralleltest // it counts the files of the whole process
func TestLeavesNoFileOpen(t *testing.T) {
	folder := t.TempDir()
	crew := crew(t, folder, store.New(filepath.Join(folder, "answers"), ""))
	names := []string{"whole", "half", "empty", "nobody", "endless", "silent"}

	write(t, filepath.Join(folder, "whole"), answer("ops", "one"))
	write(t, filepath.Join(folder, "half"), answer("ops", "one")[:60])
	write(t, filepath.Join(folder, "empty"), "")

	program := filepath.Join(folder, "ssh")

	text, err := os.ReadFile(program) //nolint:gosec // the test made this name
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	// Its children hold the pipes too, as those of a jump host do.
	extra := "case \"$*\" in *endless*) (yes & yes) ;; *silent*) (sleep 60 & sleep 60) ;; esac\n"
	write(t, program, strings.Replace(string(text), "\n", "\n"+extra, 1))

	crew.Client.Timeout = 2 * time.Second

	look(t, crew, names...)

	before := openFiles(t)

	for range 5 {
		look(t, crew, names...)
	}

	if after := openFiles(t); after > before {
		t.Errorf("%d files are open after 30 answers, and %d before them", after, before)
	}
}

func TestSaysWhichAnswerIsNotCompared(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	kept := store.New(filepath.Join(folder, "answers"), "")
	crew := crew(t, folder, kept)

	write(t, filepath.Join(folder, web1), answer("ops", "one"))

	if err := fleet.Remember(look(t, crew, web1), kept, time.Now()); err != nil {
		t.Fatalf("Remember: %v", err)
	}

	files, err := filepath.Glob(filepath.Join(folder, "answers", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %q, %v", files, err)
	}

	write(t, files[0], "{")

	found, err := crew.Look(t.Context(), []hosts.Host{{Name: web1}})
	if err == nil || !strings.HasPrefix(err.Error(), "web1 is not compared with the last time") || !found[0].Complete {
		t.Errorf("Look = %+v, %v, want a server and an error", found[0], err)
	}
}

// Behind a jump host the key that ssh does not know can be the one of the jump host.
func TestNamesTheMachineOfAKey(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ message, want string }{
		{
			"No ED25519 host key is known for [jump.example]:2222 and you have requested strict checking.\r\nHost key verification failed.\r\n",
			"ssh does not know the host key of [jump.example]:2222",
		},
		{"Host key verification failed.\n", "ssh does not know the host key of hop, on the way to it"},
		{
			"@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key for jump.example has changed and you have requested strict checking.\nHost key verification failed.\n",
			"the host key of jump.example is not the one that ssh knows",
		},
	} {
		folder := t.TempDir()
		write(t, filepath.Join(folder, "message"), test.message)

		if got := look(t, crew(t, folder, store.New(folder, "")), web1)[0].Failure; got != test.want {
			t.Errorf("failure = %q, want %q", got, test.want)
		}
	}
}

// The command that is printed has to reach the shell as the words that were meant, whatever the name is.
func TestPrintsACommandThatIsSafeToCopy(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	write(t, filepath.Join(folder, "message"), "Host key verification failed.\n")

	crew := crew(t, folder, store.New(folder, ""))
	crew.Client.Config = "/my files/it's"

	for _, name := range []string{web1, "a;id", "it's$(id)", "~root", "`id`"} {
		found := look(t, crew, name)

		command, valid := strings.CutPrefix(found[0].Advice, "connect once and compare the key: ")
		if !valid {
			t.Fatalf("advice = %q", found[0].Advice)
		}

		words, err := exec.CommandContext(t.Context(), "sh", "-c", `printf '%s\n' `+command).Output()
		if want := "ssh\n-F\n/my files/it's\n" + name + "\n"; err != nil || string(words) != want {
			t.Errorf("%s gives %q, %v, want %q", command, words, err, want)
		}
	}
}

func expect(t *testing.T, one *server.Server, since, change, unread string) {
	t.Helper()

	when := ""
	if one.ComparedWith != nil {
		when = one.ComparedWith.Format(time.DateOnly)
	}

	if when != since || len(one.Changes) != min(1, len(change)) || len(one.Unread) != min(1, len(unread)) {
		t.Fatalf("compared with %q: %+v, %+v", when, one.Changes, one.Unread)
	}

	if change != "" && !strings.Contains(one.Changes[0].Text, change) {
		t.Errorf("change = %q, want %q", one.Changes[0].Text, change)
	}

	if unread != "" && one.Unread[0].What+": "+one.Unread[0].Why != unread {
		t.Errorf("unread = %+v, want %q", one.Unread[0], unread)
	}
}
