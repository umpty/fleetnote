// Package report writes what was read for people and for programs.
package report

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/umpty/fleetnote/internal/server"
)

// Format is the version of the JSON document.
const Format = 1

// Report is one run over all servers.
type Report struct {
	Format  int              `json:"format"`
	Version string           `json:"version"`
	Made    time.Time        `json:"made"`
	Dates   string           `json:"support_dates_from"`
	Servers []*server.Server `json:"servers"`
}

// JSON returns the report as one document.
func (r *Report) JSON() ([]byte, error) {
	document, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("write JSON: %w", err)
	}

	return append(document, '\n'), nil
}

// Incomplete returns the servers that gave no answer or a part of one.
func (r *Report) Incomplete() []*server.Server {
	var missing []*server.Server

	for _, one := range r.Servers {
		if !one.Reached || !one.Complete {
			missing = append(missing, one)
		}
	}

	return missing
}
