package client

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestWSClientConnect(t *testing.T) {
	t.Parallel()

	payload, _ := json.Marshal(map[string]string{"id": "T-1"})
	ws := NewWSClient("http://example.test", "project-1", "", "sam-dev", "developer")
	ws.dial = func(ctx context.Context, url string, header http.Header) (socketConn, error) {
		if url != "ws://example.test/api/projects/project-1/ws" {
			t.Fatalf("unexpected url %s", url)
		}
		if got := header.Get("X-User-ID"); got != "sam-dev" {
			t.Fatalf("X-User-ID = %q", got)
		}
		return &fakeSocketConn{events: []Event{{Type: "task.updated", Data: payload}}}, nil
	}

	events, errs, closeFn, err := ws.Connect(context.Background())
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer closeFn()

	select {
	case event := <-events:
		if event.Type != "task.updated" {
			t.Fatalf("event.Type = %q", event.Type)
		}
	case err := <-errs:
		t.Fatalf("unexpected err = %v", err)
	}
}

func TestEventUnmarshalUsesPayload(t *testing.T) {
	t.Parallel()

	var event Event
	if err := json.Unmarshal([]byte(`{"type":"task.updated","payload":{"id":"T-1"}}`), &event); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if event.Type != "task.updated" {
		t.Fatalf("Type = %q", event.Type)
	}
	if string(event.Data) != `{"id":"T-1"}` {
		t.Fatalf("Data = %s", string(event.Data))
	}
}

type fakeSocketConn struct {
	events []Event
	index  int
}

func (f *fakeSocketConn) ReadJSON(v any) error {
	if f.index >= len(f.events) {
		return context.Canceled
	}
	typed := v.(*Event)
	*typed = f.events[f.index]
	f.index++
	return nil
}

func (f *fakeSocketConn) Close() error { return nil }
