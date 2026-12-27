package remote_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/remote"
)

const plenty = 5 * time.Minute

func TestRunsTheScript(t *testing.T) {
	t.Parallel()

	answer, err := client(t, `printf '%s\n' "$@" "$SSH_ASKPASS_REQUIRE"; cat`, plenty).Run(t.Context(), "web1", "echo hello\n")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := strings.Split(strings.TrimSpace(string(answer.Output)), "\n")
	for _, want := range []string{
		"-a", "-x", "BatchMode=yes", "ClearAllForwardings=yes", "ConnectTimeout=75", "LogLevel=ERROR",
		"ControlMaster=no", "PermitLocalCommand=no", "RemoteCommand=none", "never", "echo hello",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("ssh got %q, want %q in it", got, want)
		}
	}

	if slices.ContainsFunc(got, func(word string) bool { return strings.Contains(word, "HostKey") || word == "-F" }) {
		t.Errorf("ssh got %q, want nothing about host keys or a configuration", got)
	}

	if at := slices.Index(got, "--"); at < 0 || !slices.Equal(got[at:at+3], []string{"--", "web1", "sh -s"}) {
		t.Errorf("ssh got %q, want the host behind --", got)
	}
}

func TestPassesTheConfiguration(t *testing.T) {
	t.Parallel()

	ssh := client(t, `printf '%s ' "$@"`, plenty)
	ssh.Config = "/some/config"

	answer, err := ssh.Run(t.Context(), "web1", "")
	if err != nil || !strings.Contains(string(answer.Output), "-F /some/config -- web1") {
		t.Errorf("Run = %q, %v, want the configuration in it", answer.Output, err)
	}
}

func TestTellsFailuresApart(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, script    string
		output, message string
		want            error
	}{
		{"no connection", "echo refused >&2; exit 255", "", "refused\n", remote.ErrConnect},
		{"broken off", "echo part; exit 7", "part\n", "", remote.ErrStopped},
		{"endless answer", "while :; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done | cat", "", "", remote.ErrTooLong},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			answer, err := client(t, test.script, plenty).Run(t.Context(), "web1", "")
			if !errors.Is(err, test.want) {
				t.Errorf("Run = %v, want %v", err, test.want)
			}

			if test.output != "" && string(answer.Output) != test.output || answer.Message != test.message {
				t.Errorf("answer = %q and %q, want %q and %q", answer.Output, answer.Message, test.output, test.message)
			}

			if len(answer.Output) > 16<<20 {
				t.Errorf("kept %d bytes, want 16 MiB at most", len(answer.Output))
			}
		})
	}
}

func TestStopsEverythingWhenTheTimeIsOver(t *testing.T) {
	t.Parallel()

	note := filepath.Join(t.TempDir(), "child")
	script := "echo part; (while :; do sleep 1000; done) & echo $! > " + note + ".new; mv " + note + ".new " + note + "; wait"

	answer, err := client(t, script, 2*time.Second).Run(t.Context(), "web1", "")
	if !errors.Is(err, remote.ErrTimeout) {
		t.Errorf("Run = %v, want %v", err, remote.ErrTimeout)
	}

	content, err := os.ReadFile(note) //nolint:gosec // the test made this name
	if err != nil {
		t.Skipf("the machine was too busy to start the child: %v", err)
	}

	if string(answer.Output) != "part\n" {
		t.Errorf("output = %q, want what came in time", answer.Output)
	}

	child, err := strconv.Atoi(strings.TrimSpace(string(content)))
	if err != nil {
		t.Fatalf("child: %v", err)
	}

	for deadline := time.Now().Add(time.Minute); syscall.Kill(child, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d is still there", child)
		}
	}
}

func TestStopsWhenAsked(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := client(t, "sleep 1000", plenty).Run(ctx, "web1", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want %v", err, context.Canceled)
	}
}

func TestKeepsTheEndOfALongMessage(t *testing.T) {
	t.Parallel()

	const script = `i=0; while [ $i -lt 3000 ]; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; i=$((i+1)); done >&2; echo last >&2`

	answer, err := client(t, script, plenty).Run(t.Context(), "web1", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(answer.Message) != 64<<10 || remote.LastLine(answer.Message) != "last" {
		t.Errorf("kept %d bytes ending in %q", len(answer.Message), remote.LastLine(answer.Message))
	}
}

func TestReadsTheMessageOfSSH(t *testing.T) {
	t.Parallel()

	for message, want := range map[string]remote.Reason{
		"No ED25519 host key is known for web1 and you have requested strict checking.\nHost key verification failed.": remote.ReasonUnknownKey,
		"@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\nHost key verification failed.":                   remote.ReasonChangedKey,
		"ops@web1: Permission denied (publickey).":                                                                     remote.ReasonRefused,
		"ssh: connect to host web1 port 22: Connection refused":                                                        remote.ReasonOther,
		"ssh: Could not resolve hostname web1: Name does not resolve":                                                  remote.ReasonOther,
	} {
		if got := remote.ReasonOf(message); got != want {
			t.Errorf("ReasonOf(%q) = %d, want %d", message, got, want)
		}
	}
}

func TestFindsTheJumpHostWithTheUnknownKey(t *testing.T) {
	t.Parallel()

	const (
		// What ssh says when it has to be strict about the server itself. A jump host does not get that option.
		strict = "case \"$*\" in *-G*) echo 'user ops'; echo 'proxyjump hop1,hop2';; *StrictHostKeyChecking=yes*) %s >&2; exit 255;; esac"
		silent = "echo 'Host key verification failed.'"
		named  = "echo 'No ED25519 host key is known for web1 and you have requested strict checking.'; echo 'Host key verification failed.'"
	)

	for _, test := range []struct{ name, script, want string }{
		{"the jump host", strings.ReplaceAll(strict, "%s", "("+silent+")"), "hop1,hop2"},
		{"the server", strings.ReplaceAll(strict, "%s", "("+named+")"), ""},
		{"no jump host", "echo proxyjump none", ""},
		{"an old ssh", "exit 255", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := client(t, test.script, plenty).OnTheWay(t.Context(), "web1"); got != test.want {
				t.Errorf("OnTheWay = %q, want %q", got, test.want)
			}
		})
	}
}

func TestNeedsAProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	if _, err := remote.NewClient("", plenty); !errors.Is(err, remote.ErrNoProgram) {
		t.Errorf("NewClient = %v, want %v", err, remote.ErrNoProgram)
	}
}

func client(t *testing.T, script string, timeout time.Duration) remote.Client {
	t.Helper()

	// A child of another test that starts during the write would hold the file open, and then it cannot run.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	program := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatalf("write %s: %v", program, err)
	}

	return remote.Client{Program: program, Timeout: timeout}
}
