package tasksclient

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const occurrencesPrefix = "/api/v1/occurrences"

type memory struct {
	mu      sync.Mutex
	path    string
	answers map[string]json.RawMessage
}

type memoryFile struct {
	Answers map[string]json.RawMessage `json:"answers"`
}

func newMemory() *memory {
	return &memory{answers: map[string]json.RawMessage{}}
}

func (m *memory) load(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.path = path
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file memoryFile
	if json.Unmarshal(raw, &file) == nil && file.Answers != nil {
		m.answers = file.Answers
	}
}

func (m *memory) get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.answers[key]
	return body, ok
}

func (m *memory) put(key string, body []byte) {
	var compact bytes.Buffer
	if json.Compact(&compact, body) != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if bytes.Equal(m.answers[key], compact.Bytes()) {
		return
	}
	if strings.HasPrefix(key, occurrencesPrefix) {
		for other := range m.answers {
			if strings.HasPrefix(other, occurrencesPrefix) {
				delete(m.answers, other)
			}
		}
	}
	m.answers[key] = compact.Bytes()
	m.save()
}

func (m *memory) save() {
	if m.path == "" {
		return
	}
	raw, err := json.Marshal(memoryFile{Answers: m.answers})
	if err != nil || os.MkdirAll(filepath.Dir(m.path), 0o755) != nil {
		return
	}
	tmp := m.path + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, m.path)
	}
}
