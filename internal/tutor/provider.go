package tutor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultAgnesBaseURL = "https://api.agnes.ai/v1"
	defaultAgnesModel   = "agnes"
	agnesRequestTimeout = 60 * time.Second
)

var (
	ErrEmptyPrompt      = errors.New("prompt is required")
	ErrMissingAIKey     = errors.New("AI_API_KEY is required for agnes provider")
	ErrUpstreamRejected = errors.New("ai provider returned non-200 status")
)

type ChatRequest struct {
	Prompt   string `json:"prompt"`
	Language string `json:"language"`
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
		if len(tokens) == 0 {
			tokens = []string{"안녕하세요! ", "이음 ", "AI ", "튜터입니다."}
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
		if strings.TrimSpace(a.APIKey) == "" {
			errCh <- ErrMissingAIKey
			return
		}
		payload, _ := json.Marshal(map[string]any{
			"model":  a.Model,
			"stream": true,
			"messages": []map[string]string{
				{"role": "system", "content": "You are Ieum, a concise Korean & TOPIK tutor."},
				{"role": "user", "content": req.Prompt},
			},
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			errCh <- err
			return
		}
		httpReq.Header.Set("Authorization", "Bearer "+a.APIKey)
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := a.Client.Do(httpReq)
		if err != nil {
			errCh <- err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			errCh <- ErrUpstreamRejected
			return
		}
		if err := forwardOpenAISSE(ctx, resp.Body, tokensCh); err != nil {
			errCh <- err
		}
	}()
	return tokensCh, errCh
}

func forwardOpenAISSE(ctx context.Context, body io.Reader, tokensCh chan<- string) error {
	scanner := bufio.NewScanner(body)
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
