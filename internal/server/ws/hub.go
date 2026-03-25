package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/0xtonytr/gopro/internal/server/auth"
)

type Message struct {
	ProjectID uuid.UUID `json:"project_id"`
	Type      string    `json:"type"`
	Payload   any       `json:"payload"`
}

type Bus interface {
	Publish(ctx context.Context, message Message) error
	Subscribe(ctx context.Context) <-chan Message
}

type MemoryBus struct {
	mu          sync.RWMutex
	subscribers []chan Message
}

func NewMemoryBus() *MemoryBus {
	return &MemoryBus{}
}

func (b *MemoryBus) Publish(_ context.Context, message Message) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.subscribers {
		select {
		case sub <- message:
		default:
		}
	}

	return nil
}

func (b *MemoryBus) Subscribe(ctx context.Context) <-chan Message {
	ch := make(chan Message, 32)

	b.mu.Lock()
	b.subscribers = append(b.subscribers, ch)
	b.mu.Unlock()

	go func() {
		<-ctx.Done()
		b.mu.Lock()
		defer b.mu.Unlock()
		for i, candidate := range b.subscribers {
			if candidate == ch {
				b.subscribers = append(b.subscribers[:i], b.subscribers[i+1:]...)
				break
			}
		}
		close(ch)
	}()

	return ch
}

type Hub struct {
	bus      Bus
	upgrader websocket.Upgrader

	mu       sync.RWMutex
	clients  map[uuid.UUID]map[*client]struct{}
	presence map[uuid.UUID]map[string]struct{}

	onConnect        func(context.Context, uuid.UUID, string)
	onDisconnect     func(context.Context, uuid.UUID, string)
	onPresenceChange func(context.Context, uuid.UUID, []string)
}

type client struct {
	conn      *websocket.Conn
	projectID uuid.UUID
	userID    string
	send      chan []byte
}

func NewHub(ctx context.Context, bus Bus) *Hub {
	h := &Hub{
		bus: bus,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(*http.Request) bool { return true },
		},
		clients:  make(map[uuid.UUID]map[*client]struct{}),
		presence: make(map[uuid.UUID]map[string]struct{}),
	}

	go h.fanout(ctx)
	return h
}

func (h *Hub) Publish(ctx context.Context, projectID uuid.UUID, eventType string, payload any) error {
	return h.bus.Publish(ctx, Message{
		ProjectID: projectID,
		Type:      eventType,
		Payload:   payload,
	})
}

func (h *Hub) OnlineUsers(projectID uuid.UUID) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]string(nil), h.onlineUsersLocked(projectID)...)
}

func (h *Hub) SetHooks(
	onConnect func(context.Context, uuid.UUID, string),
	onDisconnect func(context.Context, uuid.UUID, string),
	onPresenceChange func(context.Context, uuid.UUID, []string),
) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onConnect = onConnect
	h.onDisconnect = onDisconnect
	h.onPresenceChange = onPresenceChange
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if !principal.Authenticated {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}

	projectID, err := uuid.Parse(r.URL.Query().Get("project_id"))
	if err != nil {
		http.Error(w, "invalid project_id", http.StatusBadRequest)
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	c := &client{
		conn:      conn,
		projectID: projectID,
		userID:    principal.UserID,
		send:      make(chan []byte, 32),
	}

	h.addClient(c)

	go h.writePump(c)
	h.readPump(c)
}

func (h *Hub) fanout(ctx context.Context) {
	sub := h.bus.Subscribe(ctx)
	for msg := range sub {
		envelope, err := json.Marshal(map[string]any{
			"type":       msg.Type,
			"timestamp":  time.Now().UTC(),
			"project_id": msg.ProjectID,
			"data":       msg.Payload,
			"payload":    msg.Payload,
		})
		if err != nil {
			continue
		}

		h.mu.RLock()
		for c := range h.clients[msg.ProjectID] {
			select {
			case c.send <- envelope:
			default:
			}
		}
		h.mu.RUnlock()
	}
}

func (h *Hub) addClient(c *client) {
	h.mu.Lock()
	if h.clients[c.projectID] == nil {
		h.clients[c.projectID] = make(map[*client]struct{})
	}
	h.clients[c.projectID][c] = struct{}{}

	if h.presence[c.projectID] == nil {
		h.presence[c.projectID] = make(map[string]struct{})
	}
	h.presence[c.projectID][c.userID] = struct{}{}
	onlineUsers := h.onlineUsersLocked(c.projectID)
	onConnect := h.onConnect
	onPresenceChange := h.onPresenceChange
	h.mu.Unlock()

	ctx := context.Background()
	if onConnect != nil {
		onConnect(ctx, c.projectID, c.userID)
	}
	if onPresenceChange != nil {
		onPresenceChange(ctx, c.projectID, onlineUsers)
		return
	}
	_ = h.bus.Publish(ctx, Message{
		ProjectID: c.projectID,
		Type:      "presence.update",
		Payload: map[string]any{
			"project_id":   c.projectID,
			"online_users": onlineUsers,
		},
	})
}

func (h *Hub) removeClient(c *client) {
	h.mu.Lock()
	delete(h.clients[c.projectID], c)
	if len(h.clients[c.projectID]) == 0 {
		delete(h.clients, c.projectID)
	}

	delete(h.presence[c.projectID], c.userID)
	if len(h.presence[c.projectID]) == 0 {
		delete(h.presence, c.projectID)
	}
	onlineUsers := h.onlineUsersLocked(c.projectID)
	onDisconnect := h.onDisconnect
	onPresenceChange := h.onPresenceChange
	h.mu.Unlock()

	ctx := context.Background()
	if onDisconnect != nil {
		onDisconnect(ctx, c.projectID, c.userID)
	}
	if onPresenceChange != nil {
		onPresenceChange(ctx, c.projectID, onlineUsers)
		return
	}
	_ = h.bus.Publish(ctx, Message{
		ProjectID: c.projectID,
		Type:      "presence.update",
		Payload: map[string]any{
			"project_id":   c.projectID,
			"online_users": onlineUsers,
		},
	})
}

func (h *Hub) onlineUsersLocked(projectID uuid.UUID) []string {
	users := make([]string, 0, len(h.presence[projectID]))
	for userID := range h.presence[projectID] {
		users = append(users, userID)
	}
	return users
}

func (h *Hub) writePump(c *client) {
	defer c.conn.Close()
	for msg := range c.send {
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			return
		}
	}
}

func (h *Hub) readPump(c *client) {
	defer func() {
		h.removeClient(c)
		close(c.send)
		_ = c.conn.Close()
	}()

	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}
