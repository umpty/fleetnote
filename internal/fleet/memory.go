package fleet

import (
	"errors"
	"fmt"
	"time"

	"github.com/umpty/fleetnote/internal/change"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
)

// Compare adds to each server what changed since its last answer. The error names the answers that could not be used.
func Compare(servers []*server.Server, kept store.Store) error {
	var failures []error

	for _, one := range servers {
		last, err := kept.Load(one.Name)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s is not compared with the last time: %w", one.Name, err))
		}

		if last == nil {
			continue
		}

		if one.Reached && !change.Comparable(last.Server, one) {
			one.Unread = append(one.Unread, server.Unread{
				What: "changes since " + last.Read.Format(time.DateOnly), Why: "it was read as " + last.Server.Login.User + " then",
			})

			continue
		}

		one.ComparedWith = &last.Read
		if one.Reached {
			one.Changes = change.Between(last.Server, one)
		}
	}

	return errors.Join(failures...)
}

// Remember stores the complete answers. One that broke off would hide a change the next time.
func Remember(servers []*server.Server, kept store.Store, read time.Time) error {
	var failures []error

	for _, one := range servers {
		if one.Complete {
			if err := kept.Save(one, read); err != nil {
				failures = append(failures, err)
			}
		}
	}

	return errors.Join(failures...)
}
