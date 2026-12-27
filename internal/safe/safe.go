// Package safe makes text of others fit to be shown.
package safe

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	lineLimit   = 300
	replacement = "..."
)

// Line returns text on one line, without anything that a terminal obeys or that a reader does not see.
// What it takes out stays visible as its code, such as <U+001B>.
func Line(text string) string {
	var line strings.Builder

	count := 0
	last := len(text)

	for at := 0; at < last; {
		if count == lineLimit {
			line.WriteString(replacement)

			break
		}

		symbol, size := utf8.DecodeRuneInString(text[at:])

		switch {
		case symbol == utf8.RuneError && size == 1:
			fmt.Fprintf(&line, "<0x%02X>", text[at])
		case hidden(symbol) || symbol == ' ' && (at == 0 || at+size == last):
			fmt.Fprintf(&line, "<U+%04X>", symbol)
		default:
			line.WriteRune(symbol)
		}

		at += size
		count++
	}

	return line.String()
}

// Lines applies Line to each text.
func Lines(texts []string) []string {
	lines := make([]string, len(texts))
	for i, text := range texts {
		lines[i] = Line(text)
	}

	return lines
}

// blank holds what counts as printable and leaves nothing on the screen.
const blank = "\u034f\u115f\u1160\u17b4\u17b5\u180e\u2800\u3164\uffa0"

func hidden(symbol rune) bool {
	return !unicode.IsPrint(symbol) || unicode.Is(unicode.Variation_Selector, symbol) || strings.ContainsRune(blank, symbol)
}
