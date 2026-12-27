package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

// One program at a time: they all write their coverage to the same file, and two at once get in each other's way.
//
//nolint:gochecknoglobals // it guards a directory that all tests share
var coverage sync.Mutex

// The stand-in for ssh. It takes the mark out of the script that it gets, and answers by the name of the host.
//
//nolint:gosec // no password in it is one
const ssh = `#!/bin/sh
while [ "$1" != -- ]; do shift; done
read -r mark
mark=${mark#mark=}
part() { printf '\n%s. 0 0\n\n%s%s\n' "$mark" "$mark" "$1"; }
healthy() {
  printf '%s= login\n1000\nops\n' "$mark"
  part '= system'
  printf 'Linux\n6.12.1\n#1\nx86_64\nlab\n'
  part '> release'
  printf 'ID=debian\nVERSION_ID="13"\nPRETTY_NAME="Debian GNU/Linux 13 (trixie)"\n'
  part '= clock'
  date +%s
  echo 1700000000
  part '= memory'
  printf 'MemTotal: 1000000\nMemAvailable: 500000\n'
  part '= disks'
  part '> local ext4 rw'
  printf '/dev/sda1\n/\n4096 1000 500 400 100 90\n'
}
case "$2" in
  good*) healthy; part '= end' ;;
  moody)
    healthy
    part '= ports'
    test -e "$HOME/calm" || printf 'tcp 00000000:1F90 0 1\n'
    part '= still'
    printf 'tcp 00000000:1F90 0 1\n'
    part '= end'
    ;;
  old) healthy | sed 's/13/8/g'; part '= end' ;;
  full) healthy | sed 's/500 400/50 0/'; part '= end' ;;
  named)
    healthy
    part '= updates'
    part '> dnf'
    printf 'list baseos 1798200334\n'
    printf 'missing %s made %s\n' leakDpk.example_x_leakE https://user:leakD@pk.example/x/leakE nexus_repository_leakC_el9 https://nexus/repository/leakC/el9 \
      pk.example_priv_leakA_el9 https://pk.example/priv/leakA/el9 pk.example_8443_priv_leakB_el9 https://pk.example:8443/priv/leakB/el9
    printf 'whole\n'
    part '= end'
    ;;
  half) healthy; exit 255 ;;
  cut) healthy ;;
  slow) healthy; sleep 1000 ;;
  silent) sleep 1000 ;;
  strange) printf 'This account is \033[31mnot available.\n' ;;
  bsd) printf '%s= login\n0\nroot\n' "$mark"; part '= system'; echo FreeBSD; part '= end' ;;
  key) echo 'Host key verification failed.' >&2; exit 255 ;;
  changed) printf 'REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.\n' >&2; exit 255 ;;
  refused) echo 'ops@x: Permission denied (publickey).' >&2; exit 255 ;;
  *) echo "ssh: Could not resolve hostname $2" >&2; exit 255 ;;
esac
`

const completions = "--completions"

const good = "good"

type result struct {
	code           int
	stdout, stderr string
}

type program struct {
	path   string
	folder string
}

func (p program) command(t *testing.T, arguments ...string) *exec.Cmd {
	t.Helper()

	command := exec.CommandContext(t.Context(), p.path, arguments...)
	command.Env = append(os.Environ(),
		"PATH="+p.folder+":/usr/bin:/bin",
		"HOME="+p.folder, "XDG_CONFIG_HOME="+p.folder, "XDG_STATE_HOME="+p.folder)

	return command
}

func (p program) run(t *testing.T, input string, arguments ...string) result {
	t.Helper()

	var stdout, stderr strings.Builder

	command := p.command(t, arguments...)
	command.Stdin = strings.NewReader(input)
	command.Stdout = &stdout
	command.Stderr = &stderr

	code := exitCode(t, run(command))

	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func (r result) expect(t *testing.T, code int, stdout, stderr string) {
	t.Helper()

	if r.code != code {
		t.Errorf("exit code = %d, want %d, with %q", r.code, code, r.stderr)
	}

	expect(t, "stdout", r.stdout, stdout)
	expect(t, "stderr", r.stderr, stderr)
}

func TestAnswersWithoutAServer(t *testing.T) {
	t.Parallel()

	const usage = "usage: fleetnote "

	tool := build(t)

	for _, test := range []struct {
		name      string
		arguments []string
		code      int
		stdout    string
		stderr    string
	}{
		{name: "help", arguments: []string{"--help"}, stdout: "3 the report is made, and a server was not read or in part"},
		{name: "short help", arguments: []string{"web1", "-h"}, stdout: usage},
		{name: "version", arguments: []string{"--version"}, stdout: "fleetnote "},
		{name: "script", arguments: []string{"--show-script"}, stdout: "\nfleetnote < /dev/null\n"},
		{name: "manual", arguments: []string{"--man"}, stdout: ".B \\-\\-ssh\\-config FILE\n"},
		{name: "bash", arguments: []string{completions, "bash"}, stdout: "complete -o default -F _fleetnote fleetnote"},
		{name: "zsh", arguments: []string{completions, "zsh"}, stdout: "#compdef fleetnote"},
		{name: "fish", arguments: []string{completions, "fish"}, stdout: "complete -c fleetnote -l ssh-config"},
		{name: "other shell", arguments: []string{completions, "tcsh"}, code: 2, stderr: `"tcsh" is not a shell`},
		{name: "no server", code: 2, stderr: "/fleetnote/hosts\nusage: "},
		{name: "unknown option", arguments: []string{"--unknown"}, code: 2, stderr: "arguments: there is no option --unknown\n" + usage},
		{name: "no value", arguments: []string{"--hosts"}, code: 2, stderr: "a value is missing after --hosts\n"},
		{name: "other value", arguments: []string{"--timeout", "abc"}, code: 2, stderr: "invalid value \"abc\" for --timeout: "},
		{name: "server that is an option", arguments: []string{"--", "-oProxyCommand=id"}, code: 2, stderr: "is not a name that ssh takes"},
		{name: "timeout", arguments: []string{"--timeout", "10ms", good}, code: 2, stderr: "at least 1s"},
		{name: "parallel", arguments: []string{"--parallel", "0", good}, code: 2, stderr: "1 to 256"},
		{name: "color", arguments: []string{"--color", "red", good}, code: 2, stderr: "auto, always or never"},
		{name: "list that is missing", arguments: []string{"--hosts", "/does/not/exist"}, code: 1, stderr: "list of servers: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			tool.run(t, "", test.arguments...).expect(t, test.code, test.stdout, test.stderr)
		})
	}
}

func TestReportsServers(t *testing.T) {
	t.Parallel()

	tool := build(t)

	for _, test := range []struct {
		server string
		code   int
		stdout string
		stderr string
	}{
		{good, 0, "  disk          / 56% of 3.9 MiB\n  memory        488 MiB of 977 MiB left\n", ""},
		{"old", 0, "  fault         support ended on 2020-06-30\n", ""},
		{"full", 0, "  fault         / is 100% full\n", ""},
		{"half", 3, "  in part       the connection was lost", "fleetnote: half: "},
		{"cut", 3, "  in part       the answer broke off", "fleetnote: cut: "},
		{"strange", 3, "It said: This account is <U+001B>[31mnot available.\n", "<U+001B>"},
		{"bsd", 3, "only Linux is read: this is FreeBSD", "FreeBSD"},
		{"key", 3, "ssh does not know the host key\n                connect once and compare the key: ssh key\n", "host key"},
		{"changed", 3, "the host key is not the one that ssh knows", "host key"},
		{"refused", 3, "the login was refused: ops@x: Permission denied (publickey).", "Permission denied"},
		{"nowhere", 3, "no connection: ssh: Could not resolve hostname nowhere", "Could not resolve"},
	} {
		t.Run(test.server, func(t *testing.T) {
			t.Parallel()
			tool.run(t, "", test.server).expect(t, test.code, test.stdout, test.stderr)
		})
	}
}

// dnf makes the name of a repository out of its address, with the password in it.
func TestShowsNoPasswordOfARepository(t *testing.T) {
	t.Parallel()

	tool := build(t)
	page := filepath.Join(tool.folder, "page.html")

	text := tool.run(t, "", "named", "--html", page).stdout
	document := tool.run(t, "", "named", "--json").stdout

	stored, err := filepath.Glob(filepath.Join(tool.folder, "fleetnote", "answers", "*.json"))
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored answers = %q, %v", stored, err)
	}

	files, err := exec.CommandContext(t.Context(), "cat", page, stored[0]).Output()
	if err != nil {
		t.Fatalf("cat: %v", err)
	}

	if all := text + document + string(files); strings.Contains(all, "leak") {
		t.Errorf("a secret of an address is in\n%s", all)
	}

	if want := "list of packages nexus, list of packages pk.example, list of packages pk.example:8443: the server does not have it"; !strings.Contains(text, want) {
		t.Errorf("the report does not say %q:\n%s", want, text)
	}

	want := []string{"nexus", "pk.example", "pk.example", "pk.example:8443"}

	var found struct {
		Servers []server.Server `json:"servers"`
	}
	if err := json.Unmarshal([]byte(document), &found); err != nil || len(found.Servers) != 1 || !slices.Equal(slices.Sorted(slices.Values(found.Servers[0].Updates.Missing)), want) {
		t.Errorf("the document does not say %q:\n%s, %v", want, document, err)
	}
}

func TestOneSlowServerDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()

	got := build(t).run(t, "", "slow", good, "silent", "good2", "--timeout", "3s", "--json")
	got.expect(t, 3, "", "fleetnote: silent: no answer in 3 seconds\n")

	var made report.Report
	if err := json.Unmarshal([]byte(got.stdout), &made); err != nil {
		t.Fatalf("JSON: %v", err)
	}

	for i, name := range []string{"slow", good, "silent", "good2"} {
		one := made.Servers[i]
		if one.Name != name || one.Reached != (name != "silent") {
			t.Errorf("server %d = %s, reached %v, want %s", i, one.Name, one.Reached, name)
		}
	}
}

func TestReadsTheListOfServers(t *testing.T) {
	t.Parallel()

	tool := build(t)
	tool.run(t, "good\ngood2\ngood\n", "--hosts", "-").expect(t, 0, "2 servers\n", "")
	tool.run(t, "# nothing\n", "--hosts", "-").expect(t, 2, "", "no servers given")
	tool.run(t, "good port=22\n", "--hosts", "-").expect(t, 1, "", "line 1: \"port=22\" is not a setting")

	folder := filepath.Join(tool.folder, "fleetnote")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("make %s: %v", folder, err)
	}

	if err := os.WriteFile(filepath.Join(folder, "hosts"), []byte("good site=example.org\nold\n"), 0o600); err != nil {
		t.Fatalf("write the list: %v", err)
	}

	tool.run(t, "").expect(t, 0, "2 servers, 1 with a fault\n", "")
	tool.run(t, "", good, "good2").expect(t, 0, "2 servers\n", "")
}

func TestTellsWhatChanged(t *testing.T) {
	t.Parallel()

	tool := build(t)
	calm := filepath.Join(tool.folder, "calm")

	if first := tool.run(t, "", "moody"); strings.Contains(first.stdout, "changed") {
		t.Errorf("the first report tells of a change: %s", first.stdout)
	}

	tool.run(t, "", "moody").expect(t, 0, "  changed       nothing since 20", "")

	if err := os.WriteFile(calm, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	tool.run(t, "", "moody", "--no-save").expect(t, 0, "  changed       8080/tcp was closed\n  since         20", "")
	tool.run(t, "", "moody").expect(t, 0, "  changed       8080/tcp was closed\n", "")
	tool.run(t, "", "moody").expect(t, 0, "  changed       nothing since 20", "")
	tool.run(t, "", "moody", "--timeout=1s", "--json").expect(t, 0, `"compared_with": "20`, "")

	answers, err := filepath.Glob(filepath.Join(tool.folder, "fleetnote", "answers", "*.json"))
	if err != nil || len(answers) != 1 {
		t.Fatalf("answers = %q, %v, want one", answers, err)
	}

	if err := os.WriteFile(answers[0], []byte("{"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	tool.run(t, "", "moody").expect(t, 0, "1 server\n", "moody is not compared with the last time: read the last answer")
}

func TestWritesAPage(t *testing.T) {
	t.Parallel()

	tool := build(t)
	path := filepath.Join(tool.folder, "report.html")

	tool.run(t, "", "good", "nowhere", "--quiet", "--html", path).expect(t, 3, "", "fleetnote: nowhere: no connection")

	text, err := os.ReadFile(path) //nolint:gosec // the test made this name
	if err != nil || !strings.HasPrefix(string(text), "<!doctype html>") || !strings.Contains(string(text), "Could not resolve hostname nowhere") {
		t.Errorf("page = %q, %v", text, err)
	}

	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v, want only for the owner", info.Mode(), err)
	}

	only := tool.run(t, "", "good", "--html", "-")
	only.expect(t, 0, "</html>", "")

	if strings.Contains(only.stdout, "1 server\n") {
		t.Error("the text is written as well")
	}

	tool.run(t, "", "good", "--html", "/does/not/exist/x.html").expect(t, 1, "", "fleetnote: report: folder of it: stat /does/not/exist: ")
	tool.run(t, "", "good", "--html", tool.folder).expect(t, 1, "", "is a folder")
	tool.run(t, "", "good", "--html", "-", "--json").expect(t, 2, "", "cannot be given together")
	tool.run(t, "", "good", "--quiet", "--json").expect(t, 2, "", "cannot be given together")

	if quiet := tool.run(t, "", "good", "--quiet"); quiet.stdout != "" || quiet.stderr != "" || quiet.code != 0 {
		t.Errorf("--quiet = %+v, want nothing", quiet)
	}
}

func TestFailsWhenTheAnswersCannotBeKept(t *testing.T) {
	t.Parallel()

	tool := build(t)
	if err := os.WriteFile(filepath.Join(tool.folder, "fleetnote"), nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	config := filepath.Join(tool.folder, "config")
	if err := os.WriteFile(config, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	got := tool.run(t, "good\n", "--hosts", "-", "--ssh-config", config)
	if got.code != 1 || got.stdout != "" || !strings.Contains(got.stderr, "not a directory") {
		t.Errorf("got %+v, want an error before anything is read", got)
	}

	tool.run(t, "good\n", "--hosts", "-", "--ssh-config", config, "--no-save").expect(t, 0, "1 server\n", "good is not compared with the last time")
}

func TestColoursOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	tool := build(t)
	if got := tool.run(t, "", "old"); strings.Contains(got.stdout, "\x1b") {
		t.Errorf("stdout = %q, want no colour in a pipe", got.stdout)
	}

	tool.run(t, "", "old", "key", "--color=always").expect(t, 3, "\x1b[31mfault", "fleetnote: key: ")
}

func TestFailsWithoutSSH(t *testing.T) {
	t.Parallel()

	tool := build(t)
	command := tool.command(t, good)
	command.Env = append(command.Env, "PATH="+t.TempDir())

	output, err := command.CombinedOutput()
	if code := exitCode(t, err); code != 1 || !bytes.Contains(output, []byte("there is no ssh program on the PATH")) {
		t.Errorf("exit code %d with %q", code, output)
	}
}

func TestFailsWhenOutputCannotBeWritten(t *testing.T) {
	t.Parallel()

	readOnly, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}

	t.Cleanup(func() { closeFile(t, readOnly) })

	var stderr strings.Builder

	command := build(t).command(t, good)
	command.Stdout = readOnly
	command.Stderr = &stderr

	if got := exitCode(t, run(command)); got != 1 {
		t.Errorf("exit code = %d, want 1", got)
	}

	expect(t, "stderr", stderr.String(), "fleetnote: ")
}

func TestStopsQuietlyWhenOutputIsClosed(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}

	t.Cleanup(func() { closeFile(t, writer) })
	closeFile(t, reader)

	var stderr strings.Builder

	command := build(t).command(t, "--help")
	command.Stdout = writer
	command.Stderr = &stderr

	if err := run(command); !killedBy(err, syscall.SIGPIPE) {
		t.Errorf("run: %v, want %v", err, syscall.SIGPIPE)
	}

	expect(t, "stderr", stderr.String(), "")
}

func TestStopsAtASignal(t *testing.T) {
	t.Parallel()

	tool := build(t)
	command := tool.command(t, "silent")

	var stdout strings.Builder
	command.Stdout = &stdout

	coverage.Lock()
	defer coverage.Unlock()

	if err := command.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}

	// Once the stand-in runs, the program is waiting for it.
	for deadline := time.Now().Add(time.Minute); !started(t, tool.folder) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}

	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal: %v", err)
	}

	if code := exitCode(t, command.Wait()); code != 143 {
		t.Errorf("exit code = %d, want 143", code)
	}

	expect(t, "stdout", stdout.String(), "")

	for deadline := time.Now().Add(time.Minute); started(t, tool.folder); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("ssh is still there")
		}
	}
}

// started reports whether the ssh of this test runs.
func started(t *testing.T, folder string) bool {
	t.Helper()

	return exec.CommandContext(t.Context(), "pgrep", "-f", folder+"/ssh").Run() == nil
}

func run(command *exec.Cmd) error {
	coverage.Lock()
	defer coverage.Unlock()

	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", command.Path, err)
	}

	return nil
}

func expect(t *testing.T, stream, got, want string) {
	t.Helper()

	if want == "" && got != "" && stream == "stderr" || !strings.Contains(got, want) {
		t.Errorf("%s = %q, want %q", stream, got, want)
	}
}

func exitCode(t *testing.T, err error) int {
	t.Helper()

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode()
	}

	if err != nil {
		t.Fatalf("run: %v", err)
	}

	return 0
}

func killedBy(err error, signal syscall.Signal) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return false
	}

	status, ok := exit.Sys().(syscall.WaitStatus)

	return ok && status.Signaled() && status.Signal() == signal
}

func closeFile(t *testing.T, file *os.File) {
	t.Helper()

	if err := file.Close(); err != nil {
		t.Errorf("close %s: %v", file.Name(), err)
	}
}

func build(t *testing.T) program {
	t.Helper()

	folder := t.TempDir()
	binary := filepath.Join(folder, "fleetnote-under-test")

	arguments := []string{"build", "-o", binary}
	if os.Getenv("GOCOVERDIR") != "" {
		arguments = append(arguments, "-cover", "-covermode=atomic", "-coverpkg=../../...")
	}

	if output, err := exec.CommandContext(t.Context(), "go", arguments...).CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}

	// A child of another test that starts during the write would hold the file open, and then it cannot run.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	if err := os.WriteFile(filepath.Join(folder, "ssh"), []byte(ssh), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatalf("write ssh: %v", err)
	}

	return program{path: binary, folder: folder}
}
