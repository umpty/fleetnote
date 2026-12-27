package fleet

import (
	"errors"
	"fmt"
	"time"

	"github.com/umpty/fleetnote/internal/change"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/store"
)

// compare adds what changed since the last answer of the server. The error says why nothing could be compared.
func compare(one *server.Server, kept store.Store) error {
	last, err := kept.Load(one.Name)
	if err != nil {
		return fmt.Errorf("%s is not compared with the last time: %w", one.Name, err)
	}

	switch {
	case last == nil:
	case one.Reached && !change.Comparable(last.Server, one):
		one.Unread = append(one.Unread, server.Unread{
			What: "changes since " + last.Read.Format(time.DateOnly), Why: "it was read as " + last.Server.Login.User + " then",
		})
	default:
		one.ComparedWith = &last.Read
		if one.Reached {
			one.Changes = change.Between(last.Server, one)
		}
	}

	return nil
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
