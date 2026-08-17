// Package checkpoint persists the intermediate results of the comparison
// pipeline so that an interrupted run can resume from the last completed stage
// instead of recomputing expensive work. State is stored as a single JSON
// file written atomically (temp file + rename) to survive crashes mid-write.
package checkpoint

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"goldalloc/internal/dataset"
	"goldalloc/internal/strategy"
)

// Stage names a phase of the pipeline that can be checkpointed.
type Stage string

const (
	StageClean   Stage = "clean"
	StageDCA     Stage = "dca"
	StageLump    Stage = "lump"
	StageMetrics Stage = "metrics"
	StageReport  Stage = "report"
)

// State is the persisted pipeline state. Only completed stages carry payloads.
type State struct {
	InputHash   string               `json:"input_hash"`
	UpdatedAt   time.Time            `json:"updated_at"`
	Completed   map[Stage]bool       `json:"completed"`
	Cleaned     *dataset.PriceSeries `json:"cleaned,omitempty"`
	CleanReport *dataset.CleanReport `json:"clean_report,omitempty"`
	DCA         *strategy.Ledger     `json:"dca,omitempty"`
	Lump        *strategy.Ledger     `json:"lump,omitempty"`
}

// Manager reads and writes the checkpoint file for a given directory.
type Manager struct {
	path string
	mu   sync.Mutex
}

// NewManager creates a manager whose state lives in dir. The directory is
// created if it does not exist.
func NewManager(dir string) (*Manager, error) {
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating checkpoint dir: %w", err)
	}
	return &Manager{path: filepath.Join(dir, "state.json")}, nil
}

// Path returns the on-disk location of the checkpoint file.
func (m *Manager) Path() string { return m.path }

// Load reads the checkpoint. A missing file yields an empty, fresh state rather
// than an error, so first runs are indistinguishable from corrupted-but-reset
// runs at the API level.
func (m *Manager) Load() (*State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &State{Completed: map[Stage]bool{}}, nil
		}
		return nil, fmt.Errorf("reading checkpoint: %w", err)
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("decoding checkpoint: %w", err)
	}
	if s.Completed == nil {
		s.Completed = map[Stage]bool{}
	}
	return &s, nil
}

// Save writes the state atomically. The UpdatedAt timestamp is refreshed on
// every save for diagnostics; it never influences computed results.
func (m *Manager) Save(s *State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding checkpoint: %w", err)
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("writing checkpoint temp file: %w", err)
	}
	if err := os.Rename(tmp, m.path); err != nil {
		return fmt.Errorf("committing checkpoint: %w", err)
	}
	return nil
}

// Clear removes the checkpoint file so the next run starts from scratch.
func (m *Manager) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	err := os.Remove(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// IsComplete reports whether stage has been recorded as done.
func (s *State) IsComplete(stage Stage) bool {
	return s.Completed[stage]
}

// Mark records a stage as complete.
func (s *State) Mark(stage Stage) {
	if s.Completed == nil {
		s.Completed = map[Stage]bool{}
	}
	s.Completed[stage] = true
}

// Reset clears all completion flags and payloads, keeping the input hash so
// callers can decide whether to reuse the state.
func (s *State) Reset(inputHash string) {
	s.InputHash = inputHash
	s.Completed = map[Stage]bool{}
	s.Cleaned = nil
	s.CleanReport = nil
	s.DCA = nil
	s.Lump = nil
}
