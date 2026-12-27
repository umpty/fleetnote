package store_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
)

func answer() *server.Server {
	return &server.Server{
		Name: "web1", Login: &server.Login{User: "ops"}, System: &server.System{Name: "Debian"}, Changes: []server.Change{{Text: "x"}},
	}
}

func TestKeepsTheLastAnswer(t *testing.T) {
	t.Parallel()

	folder := filepath.Join(t.TempDir(), "a", "b")
	kept := store.New(folder, "")
	read := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)

	if last, err := kept.Load("web1"); last != nil || err != nil {
		t.Errorf("Load = %+v, %v, want nothing", last, err)
	}

	if err := kept.Save(answer(), read); err != nil {
		t.Fatalf("Save: %v", err)
	}

	last, err := kept.Load("web1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !last.Read.Equal(read) || last.Server.System.Name != "Debian" || last.Server.Changes != nil {
		t.Errorf("Load = %+v", last)
	}

	if last, err := store.New(folder, "/other/config").Load("web1"); last != nil || err != nil {
		t.Errorf("another configuration has %+v, %v, want nothing", last, err)
	}
}

func TestOnlyTheOwnerCanRead(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	if err := os.Chmod(folder, 0o755); err != nil { //nolint:gosec // too open on purpose
		t.Fatalf("chmod: %v", err)
	}

	if err := store.New(folder, "").Save(answer(), time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	mode(t, folder, 0o700)

	files, err := os.ReadDir(folder)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v, want one", files, err)
	}

	mode(t, filepath.Join(folder, files[0].Name()), 0o600)

	if _, err := store.New(folder, "").Unlock(true); err != nil {
		t.Fatalf("Unlock: %v", err)
	}

	mode(t, filepath.Join(folder, "secret"), 0o600)
}

func mode(t *testing.T, path string, want fs.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	if got := info.Mode().Perm(); got != want {
		t.Errorf("mode of %s = %o, want %o", path, got, want)
	}
}

func TestRefusesWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, text, message string }{
		{"another version", `{"format":1,"server":{}}`, "stored by another version"},
		{"half a file", `{"format":2,"server":`, "read the last answer"},
		{"another secret", `{"format":2,"server":{}}`, "stored with another secret"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			folder := t.TempDir()
			kept := store.New(folder, "")

			if err := kept.Save(answer(), time.Now()); err != nil {
				t.Fatalf("Save: %v", err)
			}

			files, err := filepath.Glob(filepath.Join(folder, "*"))
			if err != nil || len(files) != 1 {
				t.Fatalf("files = %v, %v", files, err)
			}

			if err := os.WriteFile(files[0], []byte(test.text), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}

			if _, err := kept.Load("web1"); err == nil || !strings.Contains(err.Error(), test.message) {
				t.Errorf("Load = %v, want %q", err, test.message)
			}
		})
	}
}

func TestKeepsTheSecretOnlyWhenItMay(t *testing.T) {
	t.Parallel()

	folder := filepath.Join(t.TempDir(), "answers")
	unlock := func(create bool) store.Store {
		kept, err := store.New(folder, "").Unlock(create)
		if err != nil {
			t.Fatalf("Unlock: %v", err)
		}

		return kept
	}

	const text = "run --password x"

	if one, other := unlock(false), unlock(false); one.Digest(text) == other.Digest(text) {
		t.Error("two runs without a stored secret have the same one")
	}

	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a run that may not store anything made a directory: %v", err)
	}

	first, second := unlock(true), unlock(false)
	if first.Digest(text) != second.Digest(text) || first.Digest(text) == first.Digest(text+"y") || len(first.Digest(text)) != 32 {
		t.Errorf("digests are %q and %q", first.Digest(text), second.Digest(text))
	}

	if err := first.Save(answer(), time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := os.Remove(filepath.Join(folder, "secret")); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := unlock(true).Load("web1"); !errors.Is(err, store.ErrSecret) {
		t.Errorf("Load = %v, want %v", err, store.ErrSecret)
	}
}

// Several first runs at once, such as one for each group of servers, have to agree about the secret.
func TestMakesOneSecretForAllRuns(t *testing.T) {
	t.Parallel()

	const runs = 32

	folder := filepath.Join(t.TempDir(), "answers")
	digests := make(chan string, runs)

	for range runs {
		go func() {
			kept, err := store.New(folder, "").Unlock(true)
			if err != nil {
				digests <- err.Error()

				return
			}

			digests <- kept.Digest("x")
		}()
	}

	first := <-digests
	for range runs - 1 {
		if other := <-digests; other != first {
			t.Fatalf("two runs have the digests %q and %q", first, other)
		}
	}
}

func TestSaysWhichAnswerIsNotWhole(t *testing.T) {
	t.Parallel()

	kept := store.New(t.TempDir(), "")
	if err := kept.Save(&server.Server{Name: "web1"}, time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, err := kept.Load("web1"); err == nil || !strings.Contains(err.Error(), "a part of it is missing") {
		t.Errorf("Load = %v", err)
	}
}

func TestReplacesAnOpenFileByAPrivateOne(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "report.html")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil { //nolint:gosec // too open on purpose
		t.Fatalf("write: %v", err)
	}

	if err := store.Write(path, []byte("new")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	mode(t, path, 0o600)

	if text, err := os.ReadFile(path); err != nil || string(text) != "new" { //nolint:gosec // the test made this name
		t.Errorf("content = %q, %v", text, err)
	}
}

func TestLeavesNothingBehindWhenItFails(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	target := filepath.Join(folder, "folder")
	if err := os.MkdirAll(filepath.Join(target, "x"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if err := store.Write(target, []byte("new")); err == nil {
		t.Error("Write over a directory succeeded")
	}

	if err := store.Write(filepath.Join(folder, "missing", "file"), nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Write = %v, want %v", err, fs.ErrNotExist)
	}

	if files, err := os.ReadDir(folder); err != nil || len(files) != 1 {
		t.Errorf("files = %v, %v, want only the directory", files, err)
	}
}

func TestRemovesOldParts(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	old, fresh, other := filepath.Join(folder, "a.json.part-1"), filepath.Join(folder, "a.json.part-2"), filepath.Join(folder, "note")

	for _, path := range []string{old, fresh, other} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	past := time.Now().Add(-2 * time.Hour)
	if err := errors.Join(os.Chtimes(old, past, past), os.Chtimes(other, past, past)); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	if err := store.New(folder, "").Save(answer(), time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	for path, want := range map[string]bool{old: false, fresh: true, other: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: %v, want it there: %v", path, err, want)
		}
	}
}

func TestFailsWithoutADirectory(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	kept := store.New(filepath.Join(file, "folder"), "")
	if err := kept.Save(answer(), time.Now()); err == nil {
		t.Error("Save below a file succeeded")
	}

	if _, err := kept.Unlock(true); err == nil {
		t.Error("Unlock below a file succeeded")
	}

	if _, err := kept.Load("web1"); err == nil {
		t.Error("Load below a file succeeded")
	}
}
