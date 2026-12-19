package tutor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultAgnesBaseURL = "https://apihub.agnes-ai.com/v1"
	defaultAgnesModel   = "agnes-3.0-flash"
	agnesRequestTimeout = 60 * time.Second
	maxHistoryTurns     = 6
)

var (
	ErrEmptyPrompt      = errors.New("prompt is required")
	ErrMissingAIKey     = errors.New("AI_API_KEY is required for agnes provider")
	ErrUpstreamRejected = errors.New("ai provider returned non-200 status")
)

type SandboxConfig struct {
	TargetLevel     int    `json:"target_level"`
	FocusSkill      string `json:"focus_skill"`
	TeachingStyle   string `json:"teaching_style"`
	CorrectionLevel string `json:"correction_level"`
	CustomPrompt    string `json:"custom_prompt"`
	UseSandboxMock  bool   `json:"use_sandbox_mock"`
}

func DefaultSandboxConfig() SandboxConfig {
	return SandboxConfig{
		TargetLevel:     1,
		FocusSkill:      "general",
		TeachingStyle:   "gentle",
		CorrectionLevel: "detailed",
		CustomPrompt:    "",
		UseSandboxMock:  false,
	}
}

func (c SandboxConfig) Normalized() SandboxConfig {
	out := c
	if out.TargetLevel < 1 || out.TargetLevel > 6 {
		out.TargetLevel = 1
	}
	switch out.FocusSkill {
	case "general", "reading", "listening", "writing", "speaking", "grammar":
	default:
		out.FocusSkill = "general"
	}
	switch out.TeachingStyle {
	case "gentle", "structured", "exam_coach":
	default:
		out.TeachingStyle = "gentle"
	}
	switch out.CorrectionLevel {
	case "light", "detailed":
	default:
		out.CorrectionLevel = "detailed"
	}
	out.CustomPrompt = strings.TrimSpace(out.CustomPrompt)
	return out
}

type ChatTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

const ModeTranslate = "translate"

type ChatRequest struct {
	Prompt   string         `json:"prompt"`
	Language string         `json:"language"`
	History  []ChatTurn     `json:"history,omitempty"`
	Sandbox  *SandboxConfig `json:"sandbox,omitempty"`
	Mode     string         `json:"mode,omitempty"`
}

func (r ChatRequest) isTranslation() bool {
	return strings.EqualFold(strings.TrimSpace(r.Mode), ModeTranslate)
}

func buildTranslationSystemPrompt(language string) string {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "en":
		return "Translate the Korean learning material from the user into natural English. Keep line breaks and numbering. Output only the translation, without notes, romanization, or commentary."
	case "ko":
		return "사용자가 보낸 한국어 학습 자료를 쉬운 한국어로 풀어 설명하세요. 줄바꿈과 번호를 유지하고 설명문만 출력하세요."
	default:
		return "Terjemahkan materi belajar bahasa Korea dari pengguna ke Bahasa Indonesia yang alami. Pertahankan baris baru dan penomoran. Tulis hanya terjemahannya, tanpa catatan, romanisasi, atau komentar."
	}
}

type Provider interface {
	StreamReply(ctx context.Context, req ChatRequest) (<-chan string, <-chan error)
}

type FakeProvider struct {
	Tokens []string
}

func (f FakeProvider) StreamReply(ctx context.Context, req ChatRequest) (<-chan string, <-chan error) {
	tokensCh := make(chan string)
	errCh := make(chan error, 1)
	go func() {
		defer close(tokensCh)
		defer close(errCh)
		if strings.TrimSpace(req.Prompt) == "" {
			errCh <- ErrEmptyPrompt
			return
		}
		tokens := f.Tokens
		if len(tokens) == 0 && req.isTranslation() {
			tokens = []string{"[" + strings.ToLower(strings.TrimSpace(req.Language)) + "] ", req.Prompt}
		}
		if len(tokens) == 0 {
			tokens = buildSandboxPreviewTokens(req)
		}
		for _, tok := range tokens {
			select {
			case <-ctx.Done():
				errCh <- ctx.Err()
				return
			case tokensCh <- tok:
			}
		}
	}()
	return tokensCh, errCh
}

func buildSandboxPreviewTokens(req ChatRequest) []string {
	cfg := DefaultSandboxConfig()
	if req.Sandbox != nil {
		cfg = req.Sandbox.Normalized()
	}
	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "en":
		return []string{
			"안녕하세요! ",
			fmt.Sprintf("Sandbox TOPIK %d (%s/%s): ", cfg.TargetLevel, cfg.FocusSkill, cfg.TeachingStyle),
			"저는 매일 한국어를 열심히 연습합니다.\n",
			"Feedback: Keep practicing natural endings and review key particles.",
		}
	case "ko":
		return []string{
			"안녕하세요! ",
			fmt.Sprintf("TOPIK %d급 (%s/%s) 맞춤 연습입니다. ", cfg.TargetLevel, cfg.FocusSkill, cfg.TeachingStyle),
			"매일 꾸준히 문장을 소리 내어 읽어 보세요.\n",
			"피드백: 조사 사용과 어미를 자연스럽게 연결해 봅시다.",
		}
	default:
		return []string{
			"안녕하세요! ",
			fmt.Sprintf("Sandbox TOPIK %d (%s/%s): ", cfg.TargetLevel, cfg.FocusSkill, cfg.TeachingStyle),
			"저는 매일 한국어를 꾸준히 공부합니다.\n",
			"Feedback: Latih pengucapan perlahan dan perhatikan partikel topik/objek.",
		}
	}
}

type AgnesProvider struct {
	APIKey  string
	BaseURL string
	Model   string
	Client  *http.Client
}

func NewAgnesProvider(apiKey string, baseURL string, model string) AgnesProvider {
	if baseURL == "" {
		baseURL = defaultAgnesBaseURL
	}
	if model == "" {
		model = defaultAgnesModel
	}
	return AgnesProvider{
		APIKey:  apiKey,
		BaseURL: strings.TrimRight(baseURL, "/"),
		Model:   model,
		Client:  &http.Client{Timeout: agnesRequestTimeout},
	}
}

func buildTutorSystemPrompt(req ChatRequest) string {
	cfg := DefaultSandboxConfig()
	if req.Sandbox != nil {
		cfg = req.Sandbox.Normalized()
	}
	personalization := fmt.Sprintf(
		" Learner target: TOPIK %d. Focus skill: %s. Teaching style: %s. Correction depth: %s.",
		cfg.TargetLevel,
		cfg.FocusSkill,
		cfg.TeachingStyle,
		cfg.CorrectionLevel,
	)
	if cfg.CustomPrompt != "" {
		personalization += " Custom learner preference: " + cfg.CustomPrompt
	}

	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "en":
		return "You are Ieum (이음), a real-time Korean and TOPIK tutor." + personalization +
			" Reply concisely with natural Korean phrases first, followed by a brief English explanation and a clear 'Feedback:' tip on grammar, vocabulary, or pronunciation."
	case "ko":
		return "당신은 실시간 한국어 및 TOPIK 튜터 이음(이음)입니다." + personalization +
			" 자연스러운 한국어 예문과 함께 문법·어휘·발음에 대한 간결한 '피드백:'을 제공하세요."
	default:
		return "Kamu adalah Ieum (이음), tutor bahasa Korea & TOPIK real-time." + personalization +
			" Jawab ringkas dengan kalimat Korea alami terlebih dahulu, diikuti arti bahasa Indonesia dan poin 'Feedback:' tentang tata bahasa, kosakata, atau pelafalan."
	}
}

func buildMessages(req ChatRequest) []map[string]string {
	if req.isTranslation() {
		return []map[string]string{
			{"role": "system", "content": buildTranslationSystemPrompt(req.Language)},
			{"role": "user", "content": req.Prompt},
		}
	}
	messages := []map[string]string{
		{"role": "system", "content": buildTutorSystemPrompt(req)},
	}
	start := 0
	if len(req.History) > maxHistoryTurns {
		start = len(req.History) - maxHistoryTurns
	}
	for _, turn := range req.History[start:] {
		role := strings.TrimSpace(turn.Role)
		content := strings.TrimSpace(turn.Content)
		if (role == "user" || role == "assistant") && content != "" {
			messages = append(messages, map[string]string{"role": role, "content": content})
		}
	}
	messages = append(messages, map[string]string{"role": "user", "content": req.Prompt})
	return messages
}

func (a AgnesProvider) StreamReply(ctx context.Context, req ChatRequest) (<-chan string, <-chan error) {
	tokensCh := make(chan string)
	errCh := make(chan error, 1)
	go func() {
		defer close(tokensCh)
		defer close(errCh)
		if strings.TrimSpace(req.Prompt) == "" {
			errCh <- ErrEmptyPrompt
			return
		}
		if !req.isTranslation() && req.Sandbox != nil && req.Sandbox.UseSandboxMock {
			for _, tok := range buildSandboxPreviewTokens(req) {
				select {
				case <-ctx.Done():
					errCh <- ctx.Err()
					return
				case tokensCh <- tok:
				}
			}
			return
		}
		if strings.TrimSpace(a.APIKey) == "" {
			errCh <- ErrMissingAIKey
			return
		}
		payload, _ := json.Marshal(map[string]any{
			"model":    a.Model,
			"stream":   true,
			"messages": buildMessages(req),
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			errCh <- err
			return
		}
		httpReq.Header.Set("Authorization", "Bearer "+a.APIKey)
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "text/event-stream, application/json")
		resp, err := a.Client.Do(httpReq)
		if err != nil {
			errCh <- err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			errCh <- fmt.Errorf("%w (%d): %s", ErrUpstreamRejected, resp.StatusCode, strings.TrimSpace(string(snippet)))
			return
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "application/json") {
			if err := forwardJSONCompletion(ctx, resp.Body, tokensCh); err != nil {
				errCh <- err
			}
			return
		}
		if err := forwardOpenAISSE(ctx, resp.Body, tokensCh); err != nil {
			errCh <- err
		}
	}()
	return tokensCh, errCh
}

func forwardJSONCompletion(ctx context.Context, body io.Reader, tokensCh chan<- string) error {
	raw, err := io.ReadAll(io.LimitReader(body, 256*1024))
	if err != nil {
		return err
	}
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	if len(res.Choices) == 0 || res.Choices[0].Message.Content == "" {
		return errors.New("empty completion response")
	}
	content := res.Choices[0].Message.Content
	for _, word := range strings.SplitAfter(content, " ") {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case tokensCh <- word:
		}
	}
	return nil
}

func forwardOpenAISSE(ctx context.Context, body io.Reader, tokensCh chan<- string) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil || len(chunk.Choices) == 0 {
			continue
		}
		if tok := chunk.Choices[0].Delta.Content; tok != "" {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case tokensCh <- tok:
			}
		}
	}
	return scanner.Err()
}
