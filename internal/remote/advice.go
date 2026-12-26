package remote

import "strings"

// Reason is why ssh did not connect, as far as its message tells.
type Reason int

// The reasons that have an answer of their own.
const (
	ReasonOther Reason = iota
	ReasonUnknownKey
	ReasonChangedKey
	ReasonRefused
)

// ReasonOf reads the message of ssh.
func ReasonOf(message string) Reason {
	switch {
	case strings.Contains(message, "REMOTE HOST IDENTIFICATION HAS CHANGED"),
		strings.Contains(message, "REVOKED HOST KEY DETECTED"):
		return ReasonChangedKey
	case strings.Contains(message, "Host key verification failed"):
		return ReasonUnknownKey
	case strings.Contains(message, "Permission denied ("),
		strings.Contains(message, "Too many authentication failures"):
		return ReasonRefused
	default:
		return ReasonOther
	}
}

// LastLine returns the last line of the message that says something.
func LastLine(message string) string {
	lines := strings.Split(strings.TrimSpace(message), "\n")

	return strings.TrimSpace(lines[len(lines)-1])
}
