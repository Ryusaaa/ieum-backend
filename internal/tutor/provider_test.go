package tutor

import (
	"strings"
	"testing"
)

func TestBuildTutorSystemPromptRespectsLanguage(t *testing.T) {
	if !strings.Contains(buildTutorSystemPrompt("en"), "English") {
		t.Fatal("expected English prompt for en")
	}
	if !strings.Contains(buildTutorSystemPrompt("ko"), "피드백") {
		t.Fatal("expected Korean prompt for ko")
	}
	if !strings.Contains(buildTutorSystemPrompt("id"), "Indonesia") {
		t.Fatal("expected Indonesian default prompt for id")
	}
}

func TestBuildMessagesCapsHistoryTurns(t *testing.T) {
	history := make([]ChatTurn, 0, 8)
	for i := 0; i < 8; i++ {
		history = append(history, ChatTurn{Role: "user", Content: "msg"})
	}
	messages := buildMessages(ChatRequest{
		Prompt:   "latest",
		Language: "id",
		History:  history,
	})
	if len(messages) != 1+maxHistoryTurns+1 {
		t.Fatalf("len(messages) = %d, want %d", len(messages), 1+maxHistoryTurns+1)
	}
}
