package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/umpty/fleetnote/internal/hosts"
)

const (
	file            = "FILE"
	defaultTimeout  = time.Minute
	defaultParallel = 16
	mostParallel    = 256
)

// option is the one definition of an option, for the help, the completions and the manual.
type option struct {
	name  string
	value string
	text  string
}

func options() []option {
	return []option{
		{"hosts", file, "take the list of servers from here, - for standard input"},
		{"json", "", "write JSON"},
		{"color", "WHEN", "auto, always or never"},
		{"ssh-config", file, "give ssh this configuration instead of your own"},
		{"timeout", "TIME", "give up on a server after this time, 1m unless given"},
		{"parallel", "NUMBER", "read this many servers at once, 16 unless given"},
		{"show-script", "", "print what a server is asked to run"},
		{"completions", "SHELL", "print the completions for bash, zsh or fish"},
		{"man", "", "print the manual page"},
		{"help", "", "print this help"},
		{"version", "", "print the version"},
	}
}

// settings is what the command line says.
type settings struct {
	servers     []string
	list        string
	json        bool
	color       string
	config      string
	timeout     time.Duration
	parallel    int
	showScript  bool
	completions string
	manual      bool
	help        bool
	version     bool
}

var errValue = errors.New("not a value for")

func parse(arguments []string) (settings, error) {
	var given settings

	flags := flag.NewFlagSet("fleetnote", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&given.list, "hosts", "", "")
	flags.BoolVar(&given.json, "json", false, "")
	flags.StringVar(&given.color, "color", "auto", "")
	flags.StringVar(&given.config, "ssh-config", "", "")
	flags.DurationVar(&given.timeout, "timeout", defaultTimeout, "")
	flags.IntVar(&given.parallel, "parallel", defaultParallel, "")
	flags.BoolVar(&given.showScript, "show-script", false, "")
	flags.StringVar(&given.completions, "completions", "", "")
	flags.BoolVar(&given.manual, "man", false, "")
	flags.BoolVar(&given.version, "version", false, "")

	// The package stops at the first argument that is not an option. Here options may also follow the servers.
	for rest := arguments; ; {
		if err := flags.Parse(rest); errors.Is(err, flag.ErrHelp) {
			given.help = true

			return given, nil
		} else if err != nil {
			return given, fmt.Errorf("arguments: %w", err)
		}

		left := flags.Args()
		if len(left) == 0 {
			break
		}

		if before := len(rest) - len(left); before > 0 && rest[before-1] == "--" {
			given.servers = append(given.servers, left...)

			break
		}

		given.servers = append(given.servers, left[0])
		rest = left[1:]
	}

	err := given.check()

	return given, err
}

func (s *settings) check() error {
	for _, name := range s.servers {
		if _, err := hosts.Named(name); err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
	}

	switch {
	case s.timeout < time.Second:
		return fmt.Errorf("%s is %w --timeout: at least 1s", s.timeout, errValue)
	case s.parallel < 1 || s.parallel > mostParallel:
		return fmt.Errorf("%d is %w --parallel: 1 to %d", s.parallel, errValue, mostParallel)
	case s.color != "auto" && s.color != "always" && s.color != "never":
		return fmt.Errorf("%q is %w --color: auto, always or never", s.color, errValue)
	default:
		return nil
	}
}

func listPlace() string {
	if runtime.GOOS == "darwin" {
		return "~/Library/Application Support/fleetnote/hosts"
	}

	return "~/.config/fleetnote/hosts"
}

const usage = "usage: fleetnote [OPTION]... [SERVER]...\n"

func help() string {
	var text strings.Builder

	text.WriteString(usage + `
Reads servers over SSH and tells how they are. Nothing is installed or changed on them.
A server is a name that ssh knows. Without names, every server in the list is read, which is
` + listPlace() + ` unless given.

`)

	for _, one := range options() {
		text.WriteString("  " + one.spelling() + "\n")
	}

	text.WriteString(`
A line in the list is a name with, if you like, site=NAME for a name in its certificates
and backup=PATH for where its backups end up. Both may be repeated.

Exit codes: 0 every server was read, 1 no report could be made, 2 wrong usage,
3 the report is made, and a server was not read or in part

Example: fleetnote web1 db1
`)

	return text.String()
}

func (o option) spelling() string {
	const width = 22

	return fmt.Sprintf("%-*s%s", width, strings.TrimSpace("--"+o.name+" "+o.value), o.text)
}
