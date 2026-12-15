package tutor

import (
	"strings"
	"testing"
)

func TestBuildTutorSystemPromptRespectsLanguageAndSandbox(t *testing.T) {
	req := ChatRequest{
		Prompt:   "test",
		Language: "en",
		Sandbox: &SandboxConfig{
			TargetLevel:     3,
			FocusSkill:      "speaking",
			TeachingStyle:   "exam_coach",
			CorrectionLevel: "detailed",
			CustomPrompt:    "Focus on honorifics",
		},
	}
	enPrompt := buildTutorSystemPrompt(req)
	if !strings.Contains(enPrompt, "English") || !strings.Contains(enPrompt, "TOPIK 3") || !strings.Contains(enPrompt, "Focus on honorifics") {
		t.Fatalf("unexpected en prompt: %s", enPrompt)
	}

	req.Language = "ko"
	if !strings.Contains(buildTutorSystemPrompt(req), "피드백") {
		t.Fatal("expected Korean prompt for ko")
	}
	req.Language = "id"
	if !strings.Contains(buildTutorSystemPrompt(req), "Indonesia") {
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
