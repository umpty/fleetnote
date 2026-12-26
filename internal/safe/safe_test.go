package safe_test

import (
	"strings"
	"testing"

	"github.com/umpty/fleetnote/internal/safe"
)

func TestShowsWhatIsHidden(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, text, want string }{
		{"plain", "web server 1", "web server 1"},
		{"other scripts", "sérvèr 服务器", "sérvèr 服务器"},
		{"empty", "", ""},
		{"escape", "a\x1b[2Jb", "a<U+001B>[2Jb"},
		{"eight bit control", "a\u009b2J", "a<U+009B>2J"},
		{"line break", "a\nroot", "a<U+000A>root"},
		{"carriage return", "bad\rgood", "bad<U+000D>good"},
		{"direction", "gpj.\u202eexe", "gpj.<U+202E>exe"},
		{"zero width", "web\u200b1", "web<U+200B>1"},
		{"tag", "a\U000e0041", "a<U+E0041>"},
		{"other space", "a\u00a0b", "a<U+00A0>b"},
		{"blank letter", "a\u3164", "a<U+3164>"},
		{"variation", "a\ufe0f\U000e0101", "a<U+FE0F><U+E0101>"},
		{"space at the end", " a ", "<U+0020>a<U+0020>"},
		{"not text", "a\xff\xfe", "a<0xFF><0xFE>"},
		{"real replacement", "a\ufffdb", "a\ufffdb"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := safe.Line(test.text); got != test.want {
				t.Errorf("Line(%q) = %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestCutsLongText(t *testing.T) {
	t.Parallel()

	if got, want := safe.Line(strings.Repeat("é", 1_000)), strings.Repeat("é", 300)+"..."; got != want {
		t.Errorf("Line of 1000 letters = %q, want %q", got, want)
	}

	if got, want := safe.Line(strings.Repeat("a", 300)), strings.Repeat("a", 300); got != want {
		t.Errorf("Line of 300 letters = %q, want %q", got, want)
	}
}

func TestTreatsEveryLine(t *testing.T) {
	t.Parallel()

	if got, want := strings.Join(safe.Lines([]string{"a", "\x1b"}), "|"), "a|<U+001B>"; got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
}
