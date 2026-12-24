package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/gorilla/websocket"
)

const (
	wsWriteWait  = 10 * time.Second
	wsPongWait   = 60 * time.Second
	wsPingPeriod = 30 * time.Second
	wsSendCap    = 32
)

type SocialEvent struct {
	Type   string                   `json:"type"`
	Friend *repository.FriendView   `json:"friend,omitempty"`
	Post   *repository.FeedPostView `json:"post,omitempty"`
	SentAt time.Time                `json:"sent_at"`
}

type socialWSClient struct {
	hub    *SocialHub
	userID string
	conn   *websocket.Conn
	send   chan []byte
}

type SocialHub struct {
	mu      sync.RWMutex
	clients map[string]map[*socialWSClient]struct{}
}

func NewSocialHub() *SocialHub {
	return &SocialHub{
		clients: make(map[string]map[*socialWSClient]struct{}),
	}
}

func (h *SocialHub) Register(userID string, client *socialWSClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	bucket, ok := h.clients[userID]
	if !ok {
		bucket = make(map[*socialWSClient]struct{})
		h.clients[userID] = bucket
	}
	bucket[client] = struct{}{}
}

func (h *SocialHub) Unregister(userID string, client *socialWSClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	bucket, ok := h.clients[userID]
	if !ok {
		return
	}
	if _, exists := bucket[client]; exists {
		delete(bucket, client)
		close(client.send)
	}
	if len(bucket) == 0 {
		delete(h.clients, userID)
	}
}

func (h *SocialHub) BroadcastToUsers(userIDs []string, event SocialEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	seen := make(map[string]struct{}, len(userIDs))
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, uid := range userIDs {
		if uid == "" {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		for client := range h.clients[uid] {
			select {
			case client.send <- payload:
			default:
			}
		}
	}
}

func (c *socialWSClient) readPump() {
	defer func() {
		c.hub.Unregister(c.userID, c)
		_ = c.conn.Close()
	}()
	_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (c *socialWSClient) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

var socialWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(*http.Request) bool {
		return true
	},
}

func (h *SocialHandler) ServeWS(w http.ResponseWriter, r *http.Request) {
	if h.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "social websocket unavailable")
		return
	}
	token := ""
	header := r.Header.Get("Authorization")
	if strings.HasPrefix(header, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing bearer token")
		return
	}
	claims, err := auth.VerifyAccessToken(token, h.jwtSecret, time.Now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired token")
		return
	}
	conn, err := socialWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	client := &socialWSClient{
		hub:    h.hub,
		userID: claims.Sub,
		conn:   conn,
		send:   make(chan []byte, wsSendCap),
	}
	h.hub.Register(claims.Sub, client)
	if welcome, err := json.Marshal(SocialEvent{Type: "connected", SentAt: time.Now().UTC()}); err == nil {
		select {
		case client.send <- welcome:
		default:
		}
	}
	go client.writePump()
	client.readPump()
}
