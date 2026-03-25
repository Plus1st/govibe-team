package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/websocket"
)

type Event struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func (e *Event) UnmarshalJSON(raw []byte) error {
	var envelope struct {
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	e.Type = envelope.Type
	if len(envelope.Payload) > 0 {
		e.Data = envelope.Payload
		return nil
	}
	e.Data = envelope.Data
	return nil
}

type WSClient struct {
	url    string
	header http.Header
	dial   func(ctx context.Context, url string, header http.Header) (socketConn, error)
}

type socketConn interface {
	ReadJSON(v any) error
	Close() error
}

func NewWSClient(serverURL, projectID, token, userID, role string) *WSClient {
	wsURL := strings.TrimRight(serverURL, "/")
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	wsURL += "/api/projects/" + strings.TrimSpace(projectID) + "/ws"
	header := http.Header{}
	if token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	if userID != "" {
		header.Set("X-User-ID", userID)
	}
	if role != "" {
		header.Set("X-Role", role)
	}
	return &WSClient{
		url:    wsURL,
		header: header,
		dial: func(ctx context.Context, url string, header http.Header) (socketConn, error) {
			conn, _, err := websocket.DefaultDialer.DialContext(ctx, url, header)
			return conn, err
		},
	}
}

func (c *WSClient) Connect(ctx context.Context) (<-chan Event, <-chan error, func() error, error) {
	conn, err := c.dial(ctx, c.url, c.header)
	if err != nil {
		return nil, nil, nil, err
	}
	events := make(chan Event)
	errs := make(chan error, 1)
	closeFn := func() error {
		return conn.Close()
	}
	go func() {
		defer close(events)
		defer close(errs)
		for {
			var event Event
			if err := conn.ReadJSON(&event); err != nil {
				errs <- err
				return
			}
			select {
			case <-ctx.Done():
				return
			case events <- event:
			}
		}
	}()
	return events, errs, closeFn, nil
}
