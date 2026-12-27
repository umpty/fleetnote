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
	"github.com/umpty/fleetnote/internal/store"
	"github.com/umpty/fleetnote/internal/words"
)

// Fleet reads servers with one client, a number of them at a time.
type Fleet struct {
	Client   remote.Client
	Parallel int
	// Thinking is the time to read and to compare an answer that came in time.
	Thinking time.Duration
	// Kept holds the last answers.
	Kept store.Store
	// Show makes every form of the report about one server. What goes wrong in it is then told about that server only.
	Show func(one *server.Server) error
	// Read is called after each server, one call at a time.
	Read func(done int)
}

// Look reads all hosts and returns them in the order in which they were given.
func (f *Fleet) Look(ctx context.Context, all []hosts.Host) ([]*server.Server, error) {
	servers := make([]*server.Server, len(all))
	failures := make([]error, len(all))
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

			servers[i], failures[i] = f.guarded(ctx, host)

			mutex.Lock()
			defer mutex.Unlock()

			done++
			f.Read(done)
		})
	}

	group.Wait()

	return servers, errors.Join(failures...)
}

type result struct {
	server  *server.Server
	failure error
}

// guarded keeps one server from spoiling the report about the others, whatever it answers: reading an answer has a
// limit of its own, and a mistake of this program that an answer brings out is told as one about that server.
func (f *Fleet) guarded(ctx context.Context, host hosts.Host) (*server.Server, error) {
	done := make(chan result, 1)

	go func() {
		defer func() {
			if fault := recover(); fault != nil {
				done <- result{server: &server.Server{
					Name: host.Name, Failure: "its answer brought out a mistake in fleetnote: " + safe.Line(fmt.Sprint(fault)),
				}}
			}
		}()

		found, failure := f.one(ctx, host)
		failure = errors.Join(failure, f.Show(found))
		done <- result{server: found, failure: failure}
	}()

	select {
	case one := <-done:
		return one.server, one.failure
	case <-time.After(f.Client.Timeout + f.Thinking):
		return &server.Server{Name: host.Name, Failure: "its answer took too long to read"}, nil
	}
}

func (f *Fleet) one(ctx context.Context, host hosts.Host) (*server.Server, error) {
	questions := probe.New(probe.Options{
		Sites: host.Sites, Backups: host.Backups, Digest: f.Kept.Digest,
		Limit: max(time.Second, f.Client.Timeout-f.Client.Timeout/reserve),
	})
	asked := time.Now()
	answer, failure := f.Client.Run(ctx, host.Name, questions.Script())

	found, err := questions.Read(host.Name, answer.Output, asked, time.Now())
	if err != nil {
		if failure == nil || errors.Is(failure, remote.ErrStopped) {
			failure = err
		}

		lost := f.lost(ctx, host.Name, answer, failure)

		return lost, compare(lost, f.Kept)
	}

	if !found.Complete {
		found.Failure = f.reason(answer, failure)
	}

	found.Findings = judge.Findings(found)

	return found, compare(found, f.Kept)
}

// reserve is the part of the time in which the script starts nothing new, so that its end arrives in time.
const reserve = 6

// reason tells why an answer has an end that is missing.
func (f *Fleet) reason(answer remote.Answer, failure error) string {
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

func (f *Fleet) lost(ctx context.Context, name string, answer remote.Answer, failure error) *server.Server {
	lost := &server.Server{Name: name, Failure: failure.Error()}

	switch {
	case errors.Is(failure, remote.ErrConnect):
		lost.Failure, lost.Advice = f.refusal(ctx, name, answer.Message)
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

func (f *Fleet) refusal(ctx context.Context, name, message string) (failure, advice string) {
	switch remote.ReasonOf(message) {
	case remote.ReasonUnknownKey:
		owner := of(message)
		if owner == "" {
			if way := f.Client.OnTheWay(ctx, name); way != "" {
				owner = " of " + safe.Line(way) + ", on the way to it"
			}
		}

		return "ssh does not know the host key" + owner, "connect once and compare the key: " + f.command(name)
	case remote.ReasonChangedKey:
		return "the host key" + of(message) + " is not the one that ssh knows", "find out why before you connect"
	case remote.ReasonRefused:
		return "the login was refused: " + safe.Line(remote.LastLine(message)),
			"nothing is asked here, so the key has to be in the SSH agent or free of a password"
	case remote.ReasonOther:
	}

	return "no connection: " + safe.Line(remote.LastLine(message)), ""
}

// of names the machine of the key as ssh does. It can be a jump host on the way.
func of(message string) string {
	if host := remote.KeyOf(message); host != "" {
		return " of " + safe.Line(host)
	}

	return ""
}

// command returns what to type to connect by hand.
func (f *Fleet) command(name string) string {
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
