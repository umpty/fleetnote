//go:build lab

package lab_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

// TestBudgets measures the start, and a report about 50 servers of which the answers are ready at once.
func TestBudgets(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the answer of the stand-in comes from this machine, so it has to run Linux")
	}

	folder := t.TempDir()
	binary := filepath.Join(folder, "fleetnote")
	shell(t, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", binary, "../cmd/fleetnote")

	// The stand-in for ssh runs the questions on this machine once, and gives that answer to everybody.
	write(t, filepath.Join(folder, "ssh"), `#!/bin/sh
read -r mark
cat > /dev/null
sed "s/^MARK/${mark#mark=}/" "$HOME/answer"
`)
	if err := os.Chmod(filepath.Join(folder, "ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	shell(t, "sh", "-c", binary+" --show-script | sed 's/^mark=.*/mark=MARK/' | sh -s > "+folder+"/answer")

	run := func(arguments ...string) *exec.Cmd {
		command := exec.Command(binary, arguments...)
		command.Env = append(os.Environ(), "PATH="+folder+":/usr/bin:/bin", "HOME="+folder, "XDG_CONFIG_HOME="+folder+"/config", "XDG_STATE_HOME="+folder+"/state")

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%q: %v\n%s", arguments, err, output)
		}

		return command
	}

	starts := make([]time.Duration, 100)
	for i := range starts {
		begin := time.Now()
		run("--version")
		starts[i] = time.Since(begin)
	}

	slices.Sort(starts)
	t.Logf("start: median %v, 99th percentile %v", starts[50], starts[98])

	if starts[98] > 50*time.Millisecond {
		t.Errorf("the start takes %v, want 50 ms at most", starts[98])
	}

	servers := make([]string, 50)
	for i := range servers {
		servers[i] = fmt.Sprintf("server%d", i)
	}

	begin := time.Now()
	usage, _ := run(append(servers, "--html", folder+"/report.html")...).ProcessState.SysUsage().(*syscall.Rusage)

	memory := usage.Maxrss * 1024

	t.Logf("50 servers: %v, %d MB", time.Since(begin), memory/1_000_000)

	if memory > 200_000_000 || time.Since(begin) > 5*time.Second {
		t.Error("the report about 50 servers takes too much")
	}
}
