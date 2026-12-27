package main

import (
	"errors"
	"fmt"
	"strings"
)

var errShell = errors.New("is not a shell with completions: bash, zsh or fish")

func manual() string {
	var page strings.Builder

	page.WriteString(`.TH FLEETNOTE 1
.SH NAME
fleetnote \- one page about all your servers, read over SSH
.SH SYNOPSIS
.B fleetnote
[OPTION]... [SERVER]...
.SH OPTIONS
`)

	for _, one := range options() {
		fmt.Fprintf(&page, ".TP\n.B %s\n%s\n", roff(strings.TrimSpace("--"+one.name+" "+one.value)), roff(one.text))
	}

	_, notes, _ := strings.Cut(help(), "print the version\n\n")
	page.WriteString(".SH NOTES\n.nf\n" + roff(notes) + ".fi\n")

	return page.String()
}

func roff(text string) string {
	return strings.NewReplacer(`\`, `\e`, "-", `\-`).Replace(text)
}

func completions(shell string) (string, error) {
	names := make([]string, 0, len(options()))
	for _, one := range options() {
		names = append(names, "--"+one.name)
	}

	words := strings.Join(names, " ")

	switch shell {
	case "bash":
		return `_fleetnote() {
  COMPREPLY=()
  case "$2" in
    -*) mapfile -t COMPREPLY < <(compgen -W "` + words + `" -- "$2") ;;
    *)
      if declare -F _comp_compgen_known_hosts > /dev/null; then
        _comp_compgen_known_hosts -a -- "$2"
      elif declare -F _known_hosts_real > /dev/null; then
        _known_hosts_real -a -- "$2"
      fi
      ;;
  esac
}
complete -o default -F _fleetnote fleetnote
`, nil
	case "zsh":
		return "#compdef fleetnote\n_arguments " + zsh() + " '*:server:_ssh_hosts'\n", nil
	case "fish":
		return fish(), nil
	default:
		return "", fmt.Errorf("%q %w", shell, errShell)
	}
}

func zsh() string {
	parts := make([]string, 0, len(options()))

	for _, one := range options() {
		part := "--" + one.name + "[" + one.text + "]"

		switch one.value {
		case "":
		case file:
			part += ":file:_files"
		default:
			part += ":" + strings.ToLower(one.value) + ":"
		}

		parts = append(parts, "'"+part+"'")
	}

	return strings.Join(parts, " ")
}

func fish() string {
	var text strings.Builder

	for _, one := range options() {
		text.WriteString("complete -c fleetnote -l " + one.name + " -d '" + one.text + "'")

		if one.value != "" {
			text.WriteString(" -r")
		}

		text.WriteString("\n")
	}

	text.WriteString("complete -c fleetnote -f -a '(__fish_print_hostnames)'\n")

	return text.String()
}
