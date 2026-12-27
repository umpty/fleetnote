// Package hosts reads the list of servers.
package hosts

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
)

const sizeLimit = 1 << 20

// Errors in a list or a name.
var (
	ErrName    = errors.New("is not a name that ssh takes")
	ErrSetting = errors.New("is not a setting")
	ErrQuote   = errors.New("a quote is not closed")
	ErrSize    = errors.New("the list is larger than 1 MiB")
)

// Host is one server, named the way ssh knows it.
type Host struct {
	Name string
	// Sites are the names under which it shows certificates.
	Sites []string
	// Backups are the paths in which its backups end up.
	Backups []string
}

// Named makes a host of a name from the command line.
func Named(name string) (Host, error) {
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsFunc(name, unfit) {
		return Host{}, fmt.Errorf("%q %w", name, ErrName)
	}

	return Host{Name: name}, nil
}

func unfit(symbol rune) bool {
	return !unicode.IsPrint(symbol) || symbol == ' '
}

// Read reads a list with a server on each line, and settings such as site=example.org behind it.
func Read(from io.Reader) ([]Host, error) {
	text, err := io.ReadAll(io.LimitReader(from, sizeLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read the list: %w", err)
	}

	if len(text) > sizeLimit {
		return nil, ErrSize
	}

	var found []Host

	row := 0
	for line := range strings.Lines(string(text)) {
		row++

		host, err := parse(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", row, err)
		}

		if host.Name != "" {
			found = append(found, host)
		}
	}

	return found, nil
}

func parse(line string) (Host, error) {
	words, err := split(line)
	if err != nil || len(words) == 0 {
		return Host{}, err
	}

	host, err := Named(words[0])
	if err != nil {
		return Host{}, err
	}

	for _, word := range words[1:] {
		if err := host.set(word); err != nil {
			return Host{}, err
		}
	}

	return host, nil
}

func (h *Host) set(word string) error {
	name, value, _ := strings.Cut(word, "=")

	switch {
	case value == "" || strings.ContainsFunc(value, unicode.IsControl):
		return fmt.Errorf("%q %w", word, ErrSetting)
	case name == "site" && !regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`).MatchString(value):
		return fmt.Errorf("%q %w: a site is a name such as example.org", word, ErrSetting)
	case name == "site":
		h.Sites = append(h.Sites, value)
	case name == "backup":
		h.Backups = append(h.Backups, value)
	default:
		return fmt.Errorf("%q %w: there are site=NAME and backup=PATH", word, ErrSetting)
	}

	return nil
}

// split cuts a line at spaces, except in double quotes, and ends it at a # that starts a word.
func split(line string) ([]string, error) {
	var words []string

	for rest := strings.TrimSpace(line); rest != "" && rest[0] != '#'; rest = strings.TrimLeftFunc(rest, unicode.IsSpace) {
		quoted := false

		end := strings.IndexFunc(rest, func(symbol rune) bool {
			if symbol == '"' {
				quoted = !quoted
			}

			return !quoted && unicode.IsSpace(symbol)
		})
		if quoted {
			return nil, ErrQuote
		}

		if end < 0 {
			end = len(rest)
		}

		words = append(words, strings.ReplaceAll(rest[:end], `"`, ""))
		rest = rest[end:]
	}

	return words, nil
}

// Unique drops hosts that were named before.
func Unique(hosts []Host) []Host {
	seen := map[string]bool{}

	var kept []Host

	for _, host := range hosts {
		if !seen[host.Name] {
			seen[host.Name] = true

			kept = append(kept, host)
		}
	}

	return kept
}
