package shared

import (
	"strings"
	"time"
)

type WebSocketEnvelope struct {
	Type      string      `json:"type"`
	Timestamp time.Time   `json:"timestamp"`
	Payload   interface{} `json:"payload"`
}

func CanEditTasks(role string) bool {
	switch strings.TrimSpace(role) {
	case RoleOwner, RolePM, RoleDeveloper:
		return true
	default:
		return false
	}
}
