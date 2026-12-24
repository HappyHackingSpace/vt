// Package flag makes the flag of each lab: a secret that the lab hides and the
// learner finds, so that vt can tell whether a lab was solved.
//
// The flag comes from one key per machine and the template ID. It stays the same
// across restarts of a lab, keeps the image build cache, and differs between
// machines, so a published writeup does not give it away.
package flag

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const keySize = 32

// Store derives the flags from the key in a file, which it makes on first use.
type Store struct {
	path string
}

// NewStore returns a store that keeps its key at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Value returns the flag of the template with the given ID. It has the form
// FLAG{32 hex digits}, so a checker can find it without knowing it.
func (s *Store) Value(templateID string) (string, error) {
	key, err := s.key()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(templateID))
	return "FLAG{" + hex.EncodeToString(mac.Sum(nil))[:32] + "}", nil
}

// Check reports whether value is the flag of the template with the given ID.
// Spaces around the value do not count: they come with a copy and paste.
func (s *Store) Check(templateID, value string) (bool, error) {
	want, err := s.Value(templateID)
	if err != nil {
		return false, err
	}
	return hmac.Equal([]byte(want), []byte(strings.TrimSpace(value))), nil
}

// key reads the key, or makes it when the file does not exist.
func (s *Store) key() ([]byte, error) {
	if s.path == "" {
		return nil, errors.New("no place for the flag key: the home directory is unknown")
	}
	key, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s.create()
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read the flag key: %w", err)
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("the flag key %s is damaged: delete it to make a new one, which changes every flag", s.path)
	}
	return key, nil
}

func (s *Store) create() ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return nil, fmt.Errorf("cannot make the folder of the flag key: %w", err)
	}
	// O_EXCL: when two commands start a lab at once, the second one reads the
	// key of the first instead of replacing it.
	file, err := os.OpenFile(s.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return s.key()
	}
	if err != nil {
		return nil, fmt.Errorf("cannot make the flag key: %w", err)
	}
	_, err = file.Write(key)
	err = errors.Join(err, file.Close())
	if err != nil {
		// A part of a key would make every later start fail.
		err = errors.Join(err, os.Remove(s.path))
		return nil, fmt.Errorf("cannot write the flag key: %w", err)
	}
	return key, nil
}
