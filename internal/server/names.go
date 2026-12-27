package server

import "github.com/umpty/fleetnote/internal/words"

// Name returns the first name in the certificate.
func (c *Certificate) Name() string {
	if len(c.Names) == 0 {
		return "a certificate without a name"
	}

	return c.Names[0]
}

// Percent returns how full the disk is, counted like df does.
func (d *Disk) Percent() int {
	return words.Percent(d.Used, d.Used+d.Available)
}
