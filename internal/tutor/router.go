package tutor

import (
	"context"
	"os"
	"strings"
	"time"
)

type Task string

const (
	TaskChat       Task = "chat"
	TaskCascade    Task = "cascade"
	TaskCorrection Task = "correction"
	TaskTranslate  Task = "translate"
)

type Tier string

const (
	TierStandard Tier = "standard"
	TierPremium  Tier = "premium"
)

type TextProvider = Provider

type VoiceSessionRequest struct {
	UserID   string
	Language string
	Tier     Tier
}

type VoiceSession struct {
	SessionID  string    `json:"session_id"`
	Transport  string    `json:"transport"`
	Token      string    `json:"token"`
	MaxSeconds int       `json:"max_seconds"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type VoiceUsage struct {
	ActiveSeconds int     `json:"active_seconds"`
	CostUSD       float64 `json:"cost_usd"`
}

type RealtimeProvider interface {
	CreateSession(ctx context.Context, req VoiceSessionRequest) (VoiceSession, error)
	CloseSession(ctx context.Context, sessionID string) (VoiceUsage, error)
}

type Router interface {
	Text(task Task) []TextProvider
	Realtime(tier Tier) []RealtimeProvider
}

type StaticRouter struct {
	TextChains     map[Task][]TextProvider
	DefaultText    []TextProvider
	RealtimeChains map[Tier][]RealtimeProvider
}

func NewStaticRouter(primary TextProvider, fallbacks ...TextProvider) StaticRouter {
	chain := make([]TextProvider, 0, 1+len(fallbacks))
	if primary != nil {
		chain = append(chain, primary)
	}
	for _, fb := range fallbacks {
		if fb != nil {
			chain = append(chain, fb)
		}
	}
	return StaticRouter{
		DefaultText: chain,
	}
}

func (r StaticRouter) Text(task Task) []TextProvider {
	if chain, ok := r.TextChains[task]; ok && len(chain) > 0 {
		out := make([]TextProvider, len(chain))
		copy(out, chain)
		return out
	}
	out := make([]TextProvider, len(r.DefaultText))
	copy(out, r.DefaultText)
	return out
}

func (r StaticRouter) Realtime(tier Tier) []RealtimeProvider {
	if chain, ok := r.RealtimeChains[tier]; ok && len(chain) > 0 {
		out := make([]RealtimeProvider, len(chain))
		copy(out, chain)
		return out
	}
	return nil
}

func NewEnvRouter(primary TextProvider) StaticRouter {
	var fallbacks []TextProvider
	fallbackKind := strings.ToLower(strings.TrimSpace(os.Getenv("TUTOR_FALLBACK_PROVIDER")))
	fallbackKey := strings.TrimSpace(os.Getenv("TUTOR_FALLBACK_API_KEY"))
	fallbackURL := strings.TrimSpace(os.Getenv("TUTOR_FALLBACK_BASE_URL"))
	fallbackModel := strings.TrimSpace(os.Getenv("TUTOR_FALLBACK_MODEL"))
	if fallbackKind != "" && fallbackKey != "" && fallbackURL != "" && fallbackModel != "" {
		fallbacks = append(fallbacks, NewAgnesProvider(fallbackKey, fallbackURL, fallbackModel))
	}
	return NewStaticRouter(primary, fallbacks...)
}

func TaskForMode(mode string) Task {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeTranslate:
		return TaskTranslate
	case "cascade":
		return TaskCascade
	case "correction":
		return TaskCorrection
	default:
		return TaskChat
	}
}
