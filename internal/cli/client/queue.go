package client

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Queue struct {
	path string
}

func NewQueue(path string) *Queue {
	return &Queue{path: path}
}

func (q *Queue) Enqueue(kind string, payload map[string]any) (QueuedMutation, error) {
	items, err := q.All()
	if err != nil {
		return QueuedMutation{}, err
	}
	item := QueuedMutation{
		ID:        randomID(),
		Kind:      kind,
		Payload:   payload,
		CreatedAt: time.Now().UTC(),
	}
	items = append(items, item)
	return item, q.save(items)
}

func (q *Queue) All() ([]QueuedMutation, error) {
	raw, err := os.ReadFile(q.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []QueuedMutation{}, nil
		}
		return nil, fmt.Errorf("read queue: %w", err)
	}
	var items []QueuedMutation
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode queue: %w", err)
	}
	return items, nil
}

func (q *Queue) Remove(id string) error {
	items, err := q.All()
	if err != nil {
		return err
	}
	filtered := items[:0]
	for _, item := range items {
		if item.ID != id {
			filtered = append(filtered, item)
		}
	}
	return q.save(filtered)
}

func (q *Queue) save(items []QueuedMutation) error {
	if err := os.MkdirAll(filepath.Dir(q.path), 0o755); err != nil {
		return fmt.Errorf("mkdir queue dir: %w", err)
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return fmt.Errorf("encode queue: %w", err)
	}
	if err := os.WriteFile(q.path, raw, 0o600); err != nil {
		return fmt.Errorf("write queue: %w", err)
	}
	return nil
}

func randomID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}
