// Command fleetnote reads servers over SSH and writes one report about all of them.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"syscall"
	"time"

	"github.com/umpty/fleetnote/internal/fleet"
	"github.com/umpty/fleetnote/internal/hosts"
	"github.com/umpty/fleetnote/internal/page"
	"github.com/umpty/fleetnote/internal/probe"
	"github.com/umpty/fleetnote/internal/remote"
	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
	"github.com/umpty/fleetnote/internal/support"
)

const (
	exitFailure    = 1
	exitUsage      = 2
	exitIncomplete = 3
	exitSignal     = 128
)

// thinking is enough for the largest answer on a slow machine.
const thinking = 10 * time.Second

const listName = "fleetnote/hosts"

var (
	errNoServers = errors.New("no servers given")
	errStopped   = errors.New("stopped")
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) int {
	given, err := parse(arguments)
	if err != nil {
		return wrongUsage(err)
	}

	text, printed, err := given.print()
	if err != nil {
		return wrongUsage(err)
	}

	if printed {
		if err = output(text); err != nil {
			return failed(err)
		}

		return 0
	}

	servers, err := given.hosts()
	if errors.Is(err, errNoServers) {
		return wrongUsage(err)
	}

	if err != nil {
		return failed(err)
	}

	return given.report(servers)
}

// prepare finds what a report needs, before a minute is spent on reading.
func (s *settings) prepare() (client remote.Client, kept store.Store, err error) {
	if s.html != "" && s.html != "-" {
		if err = store.Room(s.html); err != nil {
			return client, kept, fmt.Errorf("report: %w", err)
		}
	}

	if client, err = remote.NewClient(s.config, s.timeout); err != nil {
		return client, kept, fmt.Errorf("start: %w", err)
	}

	if kept, err = s.memory(); err != nil {
		return client, kept, err
	}

	if kept, err = kept.Unlock(!s.noSave); err != nil {
		return client, kept, fmt.Errorf("memory: %w", err)
	}

	return client, kept, nil
}

// report asks the servers and writes the report.
func (s *settings) report(servers []hosts.Host) int {
	client, kept, err := s.prepare()
	if err != nil {
		return failed(err)
	}

	ctx, stop := context.WithCancelCause(context.Background())
	defer stop(nil)

	caught := watch(stop)

	made, failures := look(ctx, &fleet.Fleet{Client: client, Parallel: s.parallel, Kept: kept, Show: show, Thinking: thinking}, servers)

	select {
	case code := <-caught:
		return code
	default:
	}

	if failures != nil {
		failed(failures)
	}

	if err = s.tell(made); err != nil {
		return failed(err)
	}

	if !s.noSave {
		if err = fleet.Remember(made.Servers, kept, made.Made); err != nil {
			return failed(err)
		}
	}

	return s.complain(made.Incomplete())
}

// watch cancels the work at the first signal and hands over the exit code that belongs to it.
func watch(stop context.CancelCauseFunc) <-chan int {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	code := make(chan int, 1)

	go func() {
		if number, ok := (<-signals).(syscall.Signal); ok {
			code <- exitSignal + int(number)
		}

		signal.Stop(signals)
		stop(errStopped)
	}()

	return code
}

func look(ctx context.Context, crew *fleet.Fleet, servers []hosts.Host) (*report.Report, error) {
	crew.Read = func(int) {}

	if terminal(os.Stderr) {
		crew.Read = func(done int) {
			fmt.Fprintf(os.Stderr, "\r%d of %d read", done, len(servers))
		}

		crew.Read(0)

		defer fmt.Fprint(os.Stderr, "\r\x1b[K")
	}

	found, err := crew.Look(ctx, servers)
	if err != nil {
		err = fmt.Errorf("memory: %w", err)
	}

	return &report.Report{
		Format:  report.Format,
		Version: version(),
		Made:    time.Now().UTC().Truncate(time.Second),
		Dates:   support.Date(),
		Servers: found,
	}, err
}

// show makes every form of the report about one server and keeps none.
func show(one *server.Server) error {
	alone := &report.Report{Servers: []*server.Server{one}}
	alone.Text(false)

	if _, err := alone.JSON(); err != nil {
		return fmt.Errorf("report: %w", err)
	}

	if _, err := page.HTML(alone); err != nil {
		return fmt.Errorf("report: %w", err)
	}

	return nil
}

// tell writes the report in every form that was asked for.
func (s *settings) tell(made *report.Report) error {
	if s.html != "" {
		text, err := page.HTML(made)
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}

		if s.html == "-" {
			return output(string(text))
		}

		if err = store.Write(s.html, text); err != nil {
			return fmt.Errorf("report: %w", err)
		}
	}

	switch {
	case s.quiet:
		return nil
	case s.json:
		document, err := made.JSON()
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}

		return output(string(document))
	default:
		return output(made.Text(report.Paint(s.paints())))
	}
}

// complain says which servers are missing from the report, unless the report just said so in the terminal.
func (s *settings) complain(missing []*server.Server) int {
	if len(missing) == 0 {
		return 0
	}

	if s.json || s.quiet || s.html == "-" || !terminal(os.Stdout) {
		for _, one := range missing {
			fmt.Fprintf(os.Stderr, "fleetnote: %s: %s\n", one.Name, one.Failure)
		}
	}

	return exitIncomplete
}

// memory returns the place of the last answers. Another configuration of ssh can mean other servers by the same names.
func (s *settings) memory() (store.Store, error) {
	folder, err := state()
	if err != nil {
		return store.Store{}, err
	}

	config := s.config
	if config != "" {
		if config, err = filepath.Abs(config); err != nil {
			return store.Store{}, fmt.Errorf("configuration of ssh: %w", err)
		}
	}

	return store.New(filepath.Join(folder, "fleetnote", "answers"), config), nil
}

// print answers the options that need no server.
func (s *settings) print() (text string, printed bool, err error) {
	switch {
	case s.help:
		return help(), true, nil
	case s.version:
		return "fleetnote " + version() + "\n", true, nil
	case s.showScript:
		return probe.New(probe.Options{Limit: s.timeout}).Script(), true, nil
	case s.manual:
		return manual(), true, nil
	case s.completions != "":
		text, err := completions(s.completions)

		return text, true, err
	default:
		return "", false, nil
	}
}

// hosts returns the servers that were named, with their settings from the list, or else the whole list.
func (s *settings) hosts() ([]hosts.Host, error) {
	list, err := s.read()
	if err != nil {
		return nil, err
	}

	if len(s.servers) == 0 {
		if len(list) == 0 {
			place := listPlace()
			if folder := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(folder) {
				place = filepath.Join(folder, listName)
			}

			return nil, fmt.Errorf("%w: name them, or write a list in %s", errNoServers, place)
		}

		return hosts.Unique(list), nil
	}

	var found []hosts.Host

	for _, name := range s.servers {
		host, err := hosts.Named(name)
		if err != nil {
			return nil, fmt.Errorf("arguments: %w", err)
		}

		if at := slices.IndexFunc(list, func(one hosts.Host) bool { return one.Name == name }); at >= 0 {
			host = list[at]
		}

		found = append(found, host)
	}

	return hosts.Unique(found), nil
}

// read reads the list. That of the user may be missing.
func (s *settings) read() ([]hosts.Host, error) {
	if s.list == "-" {
		return listed("standard input", os.Stdin)
	}

	path := s.list
	if path == "" {
		folder, err := configuration()
		if err != nil {
			return nil, err
		}

		path = filepath.Join(folder, listName)
	}

	file, err := os.Open(path) //nolint:gosec // the user names this file
	if errors.Is(err, fs.ErrNotExist) && s.list == "" {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("list of servers: %w", err)
	}

	found, err := listed(path, file)

	return found, errors.Join(err, file.Close())
}

func listed(name string, from io.Reader) ([]hosts.Host, error) {
	found, err := hosts.Read(from)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return found, nil
}

// configuration returns the directory for settings of the user.
func configuration() (string, error) {
	if folder := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(folder) {
		return folder, nil
	}

	folder, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("directory for settings: %w", err)
	}

	return folder, nil
}

// state returns the directory for what a program remembers.
func state() (string, error) {
	if folder := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(folder) {
		return folder, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("directory for answers: %w", err)
	}

	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support"), nil
	}

	return filepath.Join(home, ".local", "state"), nil
}

func (s *settings) paints() bool {
	switch s.color {
	case "always":
		return true
	case "never":
		return false
	default:
		return terminal(os.Stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	}
}

func terminal(file *os.File) bool {
	info, err := file.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func output(text string) error {
	if _, err := os.Stdout.WriteString(text); err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}

func failed(err error) int {
	fmt.Fprintf(os.Stderr, "fleetnote: %v\n", err)

	return exitFailure
}

func wrongUsage(err error) int {
	fmt.Fprintf(os.Stderr, "fleetnote: %v\n%s", err, usage)

	return exitUsage
}

// version returns the tag the program was built from.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return runtime.Version()
	}

	return info.Main.Version
}
