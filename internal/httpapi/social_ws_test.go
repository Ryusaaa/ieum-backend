package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/gorilla/websocket"
)

func TestSocialWebSocketBroadcastsAndAuth(t *testing.T) {
	secret := "ws-social-secret"
	socialStore := &memorySocialStore{}
	hub := NewSocialHub()
	router := NewRouterWithDeps(RouterDeps{
		Pinger:        fakePinger{},
		SocialHandler: NewSocialHandlerWithHub(socialStore, hub, secret),
		JWTSecret:     secret,
	})
	server := httptest.NewServer(router)
	defer server.Close()

	wsBase := "ws" + strings.TrimPrefix(server.URL, "http")

	resp, err := http.Get(server.URL + "/v1/social/ws")
	if err != nil {
		t.Fatalf("GET ws without token failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	token, _ := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/v1/social/ws", header)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer conn.Close()

	var connected SocialEvent
	if err := conn.ReadJSON(&connected); err != nil {
		t.Fatalf("read connected event failed: %v", err)
	}
	if connected.Type != "connected" {
		t.Fatalf("expected connected event, got %q", connected.Type)
	}

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/social/feeds", bytes.NewBufferString(`{"post_type":"note","body":"Realtime WS check"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	postRes, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST feed failed: %v", err)
	}
	_ = postRes.Body.Close()
	if postRes.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", postRes.StatusCode)
	}

	var feedEvt SocialEvent
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := conn.ReadJSON(&feedEvt); err != nil {
		t.Fatalf("read feed_created event failed: %v", err)
	}
	if feedEvt.Type != "feed_created" || feedEvt.Post == nil || feedEvt.Post.Body != "Realtime WS check" {
		t.Fatalf("unexpected feed event: %+v", feedEvt)
	}
}
