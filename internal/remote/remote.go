// Package remote runs a script on another machine with the SSH program of the user.
package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	answerLimit  = 16 << 20
	messageLimit = 64 << 10
	connectShare = 4
	drainTime    = 2 * time.Second
	lostCode     = 255
)

// Errors that a caller tells apart.
var (
	ErrNoProgram = errors.New("there is no ssh program on the PATH")
	ErrTimeout   = errors.New("no complete answer in time")
	ErrTooLong   = errors.New("the answer did not end")
	ErrConnect   = errors.New("no connection")
	ErrStopped   = errors.New("the answer broke off")
	errFull      = errors.New("limit reached")
)

// Client starts ssh.
type Client struct {
	Program string
	Config  string
	Timeout time.Duration
}

// Answer is what came back, also when it is not complete.
type Answer struct {
	Output  []byte
	Message string
}

// NewClient finds the ssh program. An empty config means that of the user.
func NewClient(config string, timeout time.Duration) (Client, error) {
	program, err := exec.LookPath("ssh")
	if err != nil {
		return Client{}, fmt.Errorf("%w: %w", ErrNoProgram, err)
	}

	return Client{Program: program, Config: config, Timeout: timeout}, nil
}

// Run sends the script to the shell of the host and returns its output.
func (c Client) Run(ctx context.Context, host, script string) (Answer, error) {
	return c.start(ctx, script, append(c.arguments(), "--", host, "sh -s"))
}

func (c Client) start(ctx context.Context, script string, arguments []string) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	output := &bounded{limit: answerLimit, full: cancel}
	message := &tail{limit: messageLimit}

	command := exec.CommandContext(ctx, c.Program, arguments...) //nolint:gosec // it is ssh from the PATH
	command.Stdin = strings.NewReader(script)
	command.Stdout = output
	command.Stderr = message
	command.WaitDelay = drainTime
	command.Env = append(os.Environ(), "SSH_ASKPASS_REQUIRE=never")
	// Without a terminal nothing can ask a question, not even the ssh of a jump host, which does not get our options.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }

	err := command.Run()
	answer := Answer{Output: output.buffer.Bytes(), Message: string(message.kept)}

	return answer, c.explain(ctx, err, output.over)
}

// OnTheWay returns the jump hosts of a server when it is one of them whose key ssh does not know, and nothing when it is
// the server itself. Both make ssh say the same words. Only when it has to be strict it names the key of the server.
func (c Client) OnTheWay(ctx context.Context, host string) string {
	quick := c
	quick.Timeout /= connectShare

	settings, err := quick.start(ctx, "", append(c.arguments(), "-G", "--", host))
	if err != nil {
		return ""
	}

	for line := range strings.Lines(string(settings.Output)) {
		way, isWay := strings.CutPrefix(strings.TrimSpace(line), "proxyjump ")
		if !isWay || way == "none" {
			continue
		}

		strict := append([]string{"-o", "StrictHostKeyChecking=yes"}, c.arguments()...)

		answer, err := quick.start(ctx, "", append(strict, "--", host, "true"))
		if errors.Is(err, ErrConnect) && ReasonOf(answer.Message) == ReasonUnknownKey && KeyOf(answer.Message) == "" {
			return way
		}
	}

	return ""
}

func (Client) explain(ctx context.Context, err error, tooLong bool) error {
	exit, exited := errors.AsType[*exec.ExitError](err)

	switch {
	case tooLong:
		return ErrTooLong
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ErrTimeout
	case ctx.Err() != nil:
		return fmt.Errorf("stopped: %w", ctx.Err())
	case err == nil:
		return nil
	case exited && exit.ExitCode() == lostCode:
		return ErrConnect
	default:
		return fmt.Errorf("%w: %w", ErrStopped, err)
	}
}

func (c Client) arguments() []string {
	arguments := []string{
		"-T", "-a", "-x",
		"-o", "BatchMode=yes",
		"-o", "ClearAllForwardings=yes",
		"-o", "ConnectTimeout=" + strconv.Itoa(max(1, int((c.Timeout/connectShare).Seconds()))),
		"-o", "ControlMaster=no",
		"-o", "LogLevel=ERROR",
		"-o", "PermitLocalCommand=no",
		"-o", "RemoteCommand=none",
	}
	if c.Config != "" {
		arguments = append(arguments, "-F", c.Config)
	}

	return arguments
}

// bounded keeps output up to a limit and calls full when there is more.
type bounded struct {
	buffer bytes.Buffer
	limit  int
	over   bool
	full   func()
}

func (b *bounded) Write(data []byte) (int, error) {
	if b.buffer.Len()+len(data) > b.limit {
		b.over = true
		b.full()

		return 0, errFull
	}

	b.buffer.Write(data)

	return len(data), nil
}

// tail keeps the end of what is written to it.
type tail struct {
	kept  []byte
	limit int
}

func (t *tail) Write(data []byte) (int, error) {
	t.kept = append(t.kept, data...)
	if over := len(t.kept) - t.limit; over > 0 {
		t.kept = append(t.kept[:0], t.kept[over:]...)
	}

	return len(data), nil
}

var (
	_ io.Writer = (*bounded)(nil)
	_ io.Writer = (*tail)(nil)
)
