package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type file struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
}

type pendingEntry struct {
	Text  string `json:"text"`
	Files []file `json:"files"`
}

// store keeps processed submission IDs, pending reviews and feature settings
// in memory and writes them through to JSON files atomically.
type store struct {
	mu        sync.Mutex
	dir       string
	processed map[string]struct{}
	pending   map[string]pendingEntry
	settings  map[string]bool
}

func newStore(dir string) *store {
	s := &store{
		dir:       dir,
		processed: map[string]struct{}{},
		pending:   map[string]pendingEntry{},
		settings:  defaultSettings(),
	}
	os.MkdirAll(dir, 0o755)
	var ids []string
	if readJSON(filepath.Join(dir, "processed_ids.json"), &ids) {
		for _, id := range ids {
			s.processed[id] = struct{}{}
		}
	}
	readJSON(filepath.Join(dir, "pending.json"), &s.pending)
	if s.pending == nil {
		s.pending = map[string]pendingEntry{}
	}
	// Only known keys are taken from disk; missing ones keep their default.
	var stored map[string]bool
	readJSON(filepath.Join(dir, "settings.json"), &stored)
	for k := range s.settings {
		if v, ok := stored[k]; ok {
			s.settings[k] = v
		}
	}
	return s
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(b, v) == nil
}

func writeJSON(path string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, path)
	}
}

func (s *store) saveProcessed() {
	ids := make([]string, 0, len(s.processed))
	for id := range s.processed {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	writeJSON(filepath.Join(s.dir, "processed_ids.json"), ids)
}

func (s *store) savePending() {
	writeJSON(filepath.Join(s.dir, "pending.json"), s.pending)
}

func (s *store) empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.processed) == 0
}

func (s *store) isProcessed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.processed[id]
	return ok
}

func (s *store) markProcessed(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processed[id] = struct{}{}
	s.saveProcessed()
}

func (s *store) savePendingEntry(id, text string, files []file) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[id] = pendingEntry{Text: text, Files: files}
	s.savePending()
}

func (s *store) getPending(id string) (pendingEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.pending[id]
	return e, ok
}

func (s *store) removePending(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, id)
	s.savePending()
}

func (s *store) resetAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processed = map[string]struct{}{}
	s.pending = map[string]pendingEntry{}
	s.saveProcessed()
	s.savePending()
}

// getSettings returns a copy of the current feature settings.
func (s *store) getSettings() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool, len(s.settings))
	for k, v := range s.settings {
		out[k] = v
	}
	return out
}

// toggleSetting flips a feature and returns its new value; ok is false for an
// unknown key. Settings survive resetAll.
func (s *store) toggleSetting(key string) (on, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.settings[key]; !ok {
		return false, false
	}
	s.settings[key] = !s.settings[key]
	writeJSON(filepath.Join(s.dir, "settings.json"), s.settings)
	return s.settings[key], true
}
