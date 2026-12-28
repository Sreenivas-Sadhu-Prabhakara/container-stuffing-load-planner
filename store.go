package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/container-stuffing-load-planner/internal/load"
)

// Job is one saved planning job: the figures exactly as typed and the
// containers chosen for it. The plan itself is never stored; it is worked out
// again from these figures and the current container settings each time.
type Job struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Raw     load.RawInput  `json:"raw"`
	Counts  map[string]int `json:"counts,omitempty"`
	SavedAt string         `json:"savedAt"`
}

// Data is everything in the data file.
type Data struct {
	Settings load.Settings `json:"settings"`
	Jobs     []Job         `json:"jobs"`
}

func newData() *Data { return &Data{Settings: load.DefaultSettings(), Jobs: []Job{}} }

// Store keeps the data in memory and on disk in one plain JSON file. Writes go
// to a temporary file in the same directory and are renamed over the old one,
// so a crash or a full disk leaves the previous good file intact.
type Store struct {
	mu   sync.RWMutex
	path string
	data *Data
}

// OpenStore loads the data file, or starts with the default settings if there
// is not one yet. It does not create the file until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, data: newData()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		// An empty file is a cut-off one. Opening it as new would quietly put
		// the typical container figures back in place of the owner's own.
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start again", absolute)
	}
	loaded := &Data{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (%w): restore your backup copy, or delete the file to start again", absolute, err)
	}
	if len(loaded.Settings.Containers) == 0 {
		return nil, fmt.Errorf("the data file %s has no container settings in it: it is not this tool's file, or it is damaged", absolute)
	}
	if loaded.Jobs == nil {
		loaded.Jobs = []Job{}
	}
	s.data = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the data under a read lock. fn must not keep it.
func (s *Store) Read(fn func(d *Data)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.data)
}

// Write runs fn against a copy, saves the copy, and only then makes it the
// data. If fn or the save fails, memory and disk both keep what they had.
func (s *Store) Write(fn func(d *Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.data)
	if err != nil {
		return fmt.Errorf("could not copy the data: %w", err)
	}
	next := &Data{}
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the data: %w", err)
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (s *Store) save(d *Data) error {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the data: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// Order quantities and freight quotes are commercial figures: readable by
	// the file's owner only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
