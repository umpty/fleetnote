package server

import (
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/words"
)

// Name returns the first name in the certificate.
func (c *Certificate) Name() string {
	if len(c.Names) == 0 {
		return "a certificate without a name"
	}

	return c.Names[0]
}

// Shown reports whether a port showed the certificate, so that somebody gets to see it.
func (c *Certificate) Shown() bool {
	return slices.ContainsFunc(c.Seen, func(place string) bool { return strings.HasPrefix(place, "port ") })
}

// Percent returns how full the disk is, counted like df does.
func (d *Disk) Percent() int {
	return words.Percent(d.Used, d.Used+d.Available)
}

// FullName tells whose container it is when it is not one of root, because each user can have one of the same name.
func (c *Container) FullName() string {
	if c.Owner == "" || c.Owner == "root" {
		return c.Name
	}

	return c.Name + " of " + c.Owner
}

// Urgent counts the updates for security.
func (u *Updates) Urgent() int {
	count := 0

	for i := range u.Waiting {
		if u.Waiting[i].Security {
			count++
		}
	}

	return count
}
