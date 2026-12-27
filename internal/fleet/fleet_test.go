package fleet_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/fleet"
	"github.com/umpty/fleetnote/internal/hosts"
	"github.com/umpty/fleetnote/internal/remote"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
)

const web1 = "web1"

func one(user, system string) *server.Server {
	return &server.Server{
		Name: web1, Reached: true, Complete: true, Login: &server.Login{User: user}, System: &server.System{Name: system},
	}
}

func TestComparesWithTheLastCompleteAnswer(t *testing.T) {
	t.Parallel()

	kept := store.New(t.TempDir(), "")
	read := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)

	if err := fleet.Remember([]*server.Server{one("ops", "Debian 12")}, kept, read); err != nil {
		t.Fatalf("Remember: %v", err)
	}

	broken := one("ops", "Debian 13")
	broken.Complete = false

	if err := fleet.Remember([]*server.Server{broken}, kept, read.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("Remember: %v", err)
	}

	now, other, lost := one("ops", "Debian 13"), one("root", "Debian 13"), &server.Server{Name: web1}
	if err := fleet.Compare([]*server.Server{now, other, lost}, kept); err != nil {
		t.Fatalf("Compare: %v", err)
	}

	expect(t, now, "2026-12-01", "Debian 13 instead of Debian 12", "")
	expect(t, other, "", "", "changes since 2026-12-01: it was read as ops then")
	expect(t, lost, "2026-12-01", "", "")
}

// The command that is printed has to reach the shell as the words that were meant, whatever the name is.
func TestPrintsACommandThatIsSafeToCopy(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	program := filepath.Join(folder, "ssh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho 'Host key verification failed.' >&2\nexit 255\n"), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatalf("write: %v", err)
	}

	crew := fleet.Fleet{
		Client:   remote.Client{Program: program, Config: "/my files/it's", Timeout: time.Minute},
		Parallel: 1,
		Read:     func(int) {},
	}

	for _, name := range []string{web1, "a;id", "it's$(id)", "~root", "`id`"} {
		found := crew.Look(t.Context(), []hosts.Host{{Name: name}})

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
