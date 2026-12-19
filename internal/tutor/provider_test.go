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

func TestBuildMessagesTranslationModeUsesTranslatorPromptWithoutHistory(t *testing.T) {
	messages := buildMessages(ChatRequest{
		Prompt:   "가계부를 써요.",
		Language: "id",
		Mode:     "translate",
		History:  []ChatTurn{{Role: "user", Content: "old"}},
		Sandbox:  &SandboxConfig{UseSandboxMock: true},
	})
	if len(messages) != 2 {
		t.Fatalf("len(messages) = %d, want 2", len(messages))
	}
	if !strings.Contains(messages[0]["content"], "Terjemahkan") {
		t.Fatalf("unexpected system prompt: %s", messages[0]["content"])
	}
	if messages[1]["content"] != "가계부를 써요." {
		t.Fatalf("unexpected user content: %s", messages[1]["content"])
	}
}

func TestBuildMessagesWithoutModeKeepsTutorPrompt(t *testing.T) {
	messages := buildMessages(ChatRequest{Prompt: "hi", Language: "en"})
	if strings.Contains(messages[0]["content"], "Translate the Korean") {
		t.Fatal("tutor request must not use translation prompt")
	}
}
