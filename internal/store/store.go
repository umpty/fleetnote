// Package store keeps the last answer of each server, readable by its owner only.
package store

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/umpty/fleetnote/internal/server"
)

const (
	format     = 2
	secretSize = 32
	private    = 0o600
	folderMode = 0o700
	leftover   = time.Hour
)

var (
	// ErrFormat means that a stored answer was written by another version.
	ErrFormat = errors.New("it was stored by another version")
	// ErrSecret means that the secret is not the one from the time of the answer.
	ErrSecret = errors.New("it was stored with another secret")
)

const proof = "proof"

// Store is a directory with one file for each server.
type Store struct {
	folder string
	config string
	secret []byte
}

// Answer is one stored answer.
type Answer struct {
	Format int       `json:"format"`
	Read   time.Time `json:"read"`
	// Proof tells whether the digests in the answer were made with the secret that is here now.
	Proof  string         `json:"proof"`
	Server *server.Server `json:"server"`
}

// New makes a store in a directory. The same name in another configuration of ssh is another server.
func New(folder, config string) Store {
	return Store{folder: folder, config: config}
}

func (s Store) path(name string) string {
	sum := sha256.Sum256([]byte(s.config + "\x00" + name))

	return filepath.Join(s.folder, hex.EncodeToString(sum[:])+".json")
}

// Unlock returns the store with its secret, which Digest needs. Without a stored one, and when none may be stored, the
// secret holds for this run only.
func (s Store) Unlock(create bool) (Store, error) { //nolint:revive // it is the option of the user
	path := filepath.Join(s.folder, "secret")

	if create {
		unlock, err := s.lock()
		if err != nil {
			return s, err
		}

		defer unlock()
	}

	secret, err := os.ReadFile(path) //nolint:gosec // it lies in the directory of this program
	if err != nil && create && !errors.Is(err, fs.ErrNotExist) {
		return s, fmt.Errorf("read the secret: %w", err)
	}

	s.secret = secret
	if len(secret) == secretSize {
		return s, nil
	}

	s.secret = make([]byte, secretSize)
	if _, err = rand.Read(s.secret); err != nil {
		return s, fmt.Errorf("make a secret: %w", err)
	}

	if !create {
		return s, nil
	}

	return s, Write(path, s.secret)
}

// lock makes the directory and waits until no other run of this program makes a secret in it.
func (s Store) lock() (unlock func(), err error) {
	if err := s.prepare(); err != nil {
		return nil, err
	}

	folder, err := os.Open(s.folder)
	if err != nil {
		return nil, fmt.Errorf("directory for answers: %w", err)
	}

	for {
		err = syscall.Flock(int(folder.Fd()), syscall.LOCK_EX) //nolint:gosec // a descriptor fits
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}

	if err != nil {
		return nil, fmt.Errorf("lock the directory for answers: %w", errors.Join(err, folder.Close()))
	}

	return func() { _ = folder.Close() }, nil //nolint:errcheck // it was only read
}

// Digest makes a short text of a longer one. The secret lies beside the answers, so that nobody who only sees the short
// text can try what the long one was.
func (s Store) Digest(text string) string {
	sum := hmac.New(sha256.New, s.secret)
	sum.Write([]byte(text))

	return hex.EncodeToString(sum.Sum(nil)[:secretSize/2])
}

// Load returns the last answer of a server, or nil when there is none.
func (s Store) Load(name string) (*Answer, error) {
	text, err := os.ReadFile(s.path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // there is none, and that is not an error
	} else if err != nil {
		return nil, fmt.Errorf("read the last answer: %w", err)
	}

	var answer Answer
	if err = json.Unmarshal(text, &answer); err != nil {
		return nil, fmt.Errorf("read the last answer: %w", err)
	}

	if answer.Format != format {
		return nil, ErrFormat
	}

	if answer.Proof != s.Digest(proof) {
		return nil, ErrSecret
	}

	if answer.Server == nil || answer.Server.System == nil || answer.Server.Login == nil {
		return nil, fmt.Errorf("read the last answer: %w", errIncomplete)
	}

	return &answer, nil
}

var errIncomplete = errors.New("a part of it is missing")

// Save stores an answer in one step, so that a stop halfway leaves the old one.
func (s Store) Save(one *server.Server, read time.Time) error {
	if err := s.prepare(); err != nil {
		return err
	}

	kept := *one
	kept.Changes = nil
	kept.ComparedWith = nil

	text, err := json.Marshal(Answer{Format: format, Read: read, Proof: s.Digest(proof), Server: &kept})
	if err != nil {
		return fmt.Errorf("store the answer: %w", err)
	}

	return Write(s.path(one.Name), text)
}

// prepare makes the directory, and removes what a run that was killed left in it.
func (s Store) prepare() error {
	if err := os.MkdirAll(s.folder, folderMode); err != nil {
		return fmt.Errorf("directory for answers: %w", err)
	}

	if err := os.Chmod(s.folder, folderMode); err != nil { //nolint:gosec // a directory needs the right to enter
		return fmt.Errorf("directory for answers: %w", err)
	}

	parts, err := filepath.Glob(filepath.Join(s.folder, "*.json"+marker+"*"))
	if err != nil {
		return fmt.Errorf("directory for answers: %w", err)
	}

	for _, part := range parts {
		info, err := os.Lstat(part)
		if err != nil || time.Since(info.ModTime()) < leftover {
			continue
		}

		if err = os.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove a part of a file: %w", err)
		}
	}

	return nil
}

// Room reports whether a file can be written here, as far as that shows without writing it.
func Room(path string) error {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return fmt.Errorf("%s %w", path, errFolder)
	}

	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		return fmt.Errorf("folder of it: %w", err)
	}

	return nil
}

var errFolder = errors.New("is a folder")

const marker = ".part-"

// Write replaces a file in one step. The new one is readable by its owner only, whatever the old one was.
func Write(path string, text []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+marker+"*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	_, err = file.Write(text)
	err = errors.Join(err, file.Chmod(private), file.Sync(), file.Close())

	if err == nil {
		err = os.Rename(file.Name(), path)
	}

	if err != nil {
		return fmt.Errorf("write %s: %w", path, errors.Join(err, os.Remove(file.Name())))
	}

	return nil
}
