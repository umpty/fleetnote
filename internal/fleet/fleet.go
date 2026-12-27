// Package fleet reads many servers at once.
package fleet

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/umpty/fleetnote/internal/hosts"
	"github.com/umpty/fleetnote/internal/judge"
	"github.com/umpty/fleetnote/internal/probe"
	"github.com/umpty/fleetnote/internal/remote"
	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
	"github.com/umpty/fleetnote/internal/words"
)

// Fleet reads servers with one client, a number of them at a time.
type Fleet struct {
	Client   remote.Client
	Parallel int
	// Read is called after each server, one call at a time.
	Read func(done int)
}

// Look reads all hosts and returns them in the order in which they were given.
func (f Fleet) Look(ctx context.Context, all []hosts.Host) []*server.Server {
	servers := make([]*server.Server, len(all))
	free := make(chan struct{}, f.Parallel)

	var (
		group sync.WaitGroup
		mutex sync.Mutex
		done  int
	)

	for i, host := range all {
		group.Go(func() {
			free <- struct{}{}

			defer func() { <-free }()

			servers[i] = f.one(ctx, host)

			mutex.Lock()
			defer mutex.Unlock()

			done++
			f.Read(done)
		})
	}

	group.Wait()

	return servers
}

func (f Fleet) one(ctx context.Context, host hosts.Host) *server.Server {
	questions := probe.New(host.Sites, host.Backups)
	asked := time.Now()
	answer, failure := f.Client.Run(ctx, host.Name, questions.Script())

	found, err := questions.Read(host.Name, answer.Output, asked, time.Now())
	if err != nil {
		if failure == nil || errors.Is(failure, remote.ErrStopped) {
			failure = err
		}

		return f.lost(host.Name, answer, failure)
	}

	if !found.Complete {
		found.Failure = f.reason(answer, failure)
	}

	found.Findings = judge.Findings(found)

	return found
}

// reason tells why an answer has an end that is missing.
func (f Fleet) reason(answer remote.Answer, failure error) string {
	switch {
	case failure == nil, errors.Is(failure, remote.ErrStopped):
		return "the answer broke off"
	case errors.Is(failure, remote.ErrTimeout):
		return "no complete answer in " + words.Length(f.Client.Timeout)
	case errors.Is(failure, remote.ErrConnect):
		if said := remote.LastLine(answer.Message); said != "" {
			return "the connection was lost: " + safe.Line(said)
		}

		return "the connection was lost"
	default:
		return failure.Error()
	}
}

func (f Fleet) lost(name string, answer remote.Answer, failure error) *server.Server {
	lost := &server.Server{Name: name, Failure: failure.Error()}

	switch {
	case errors.Is(failure, remote.ErrConnect):
		lost.Failure, lost.Advice = f.refusal(name, answer.Message)
	case errors.Is(failure, remote.ErrTimeout):
		lost.Failure = "no answer in " + words.Length(f.Client.Timeout)
	case errors.Is(failure, probe.ErrNoAnswer):
		if said := remote.LastLine(string(answer.Output) + "\n" + answer.Message); said != "" {
			lost.Failure += ". It said: " + safe.Line(said)
		}
	default:
	}

	return lost
}

func (f Fleet) refusal(name, message string) (failure, advice string) {
	switch remote.ReasonOf(message) {
	case remote.ReasonUnknownKey:
		return "ssh does not know its host key", "connect once and compare the key: " + f.command(name)
	case remote.ReasonChangedKey:
		return "its host key is not the one that ssh knows", "find out why before you connect"
	case remote.ReasonRefused:
		return "the login was refused: " + safe.Line(remote.LastLine(message)),
			"nothing is asked here, so the key has to be in the SSH agent or free of a password"
	case remote.ReasonOther:
	}

	return "no connection: " + safe.Line(remote.LastLine(message)), ""
}

// command returns what to type to connect by hand.
func (f Fleet) command(name string) string {
	if f.Client.Config == "" {
		return "ssh " + quote(name)
	}

	return fmt.Sprintf("ssh -F %s %s", quote(f.Client.Config), quote(name))
}

func quote(word string) string {
	if regexp.MustCompile(`^[\w@.:/+%][\w@.:/+%-]*$`).MatchString(word) {
		return word
	}

	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
