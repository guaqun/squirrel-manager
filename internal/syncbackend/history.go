package syncbackend

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"squirrel-manager/internal/rime"
)

const HistoryLimit = 50
const HistoryFileLimit = 20

type Trigger string

const (
	Manual    Trigger = "manual"
	Scheduled Trigger = "scheduled"
)

// Store only structured metadata and a bounded sample of changed basenames.
// Raw errors, endpoints, log output and file contents stay out of the history.
type HistoryEntry struct {
	Started    time.Time        `json:"started"`
	DurationMS int64            `json:"duration_ms"`
	Trigger    Trigger          `json:"trigger"`
	Backend    BackendType      `json:"backend"`
	Outcome    rime.SyncOutcome `json:"outcome"`
	Message    string           `json:"message"`
	Pulled     int              `json:"pulled,omitempty"`
	Pushed     int              `json:"pushed,omitempty"`
	Skipped    int              `json:"skipped,omitempty"`
	Local      int              `json:"local,omitempty"`
	Files      []string         `json:"files,omitempty"`
}

func historyPath(dir string) string { return filepath.Join(dir, "sync-history.json") }

func LoadHistory(dir string) ([]HistoryEntry, error) {
	data, err := os.ReadFile(historyPath(dir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []HistoryEntry
	if err = json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("同步历史读取失败: %w", err)
	}
	return entries[:min(len(entries), HistoryLimit)], nil
}

// appendHistory runs while Session holds the cross-process sync lock.
func appendHistory(dir string, entry HistoryEntry) error {
	entries, err := LoadHistory(dir)
	if err != nil {
		return err
	}
	data, err := json.Marshal(append([]HistoryEntry{entry}, entries[:min(len(entries), HistoryLimit-1)]...))
	if err != nil {
		return err
	}
	return rime.AtomicWriteFile(historyPath(dir), data, 0o600)
}

func (h *HistoryEntry) addFiles(prefix string, names []string) {
	for _, name := range names {
		if len(h.Files) >= HistoryFileLimit {
			break
		}
		h.Files = append(h.Files, prefix+filepath.Base(name))
	}
}
