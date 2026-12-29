package tutor

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultChatPerMinute        = 20
	defaultChatPerDay           = 200
	defaultCascadeMinutesPerDay = 30
	defaultPremiumMinutesPerDay = 5
	budgetDisablePremiumRatio   = 0.80
	budgetFallbackOnlyRatio     = 1.00
)

type QuotaConfig struct {
	ChatPerMinute        int
	ChatPerDay           int
	CascadeMinutesPerDay int
	PremiumMinutesPerDay int
	MonthlyBudgetUSD     float64
}

func DefaultQuotaConfig() QuotaConfig {
	return QuotaConfig{
		ChatPerMinute:        defaultChatPerMinute,
		ChatPerDay:           defaultChatPerDay,
		CascadeMinutesPerDay: defaultCascadeMinutesPerDay,
		PremiumMinutesPerDay: defaultPremiumMinutesPerDay,
		MonthlyBudgetUSD:     0,
	}
}

func LoadQuotaConfigFromEnv() QuotaConfig {
	cfg := DefaultQuotaConfig()
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("TUTOR_CHAT_PER_MIN"))); err == nil && v > 0 {
		cfg.ChatPerMinute = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("TUTOR_CHAT_PER_DAY"))); err == nil && v > 0 {
		cfg.ChatPerDay = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("TUTOR_CASCADE_MINUTES_PER_DAY"))); err == nil && v > 0 {
		cfg.CascadeMinutesPerDay = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("TUTOR_PREMIUM_MINUTES_PER_DAY"))); err == nil && v > 0 {
		cfg.PremiumMinutesPerDay = v
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("TUTOR_MONTHLY_BUDGET_USD")), 64); err == nil && v > 0 {
		cfg.MonthlyBudgetUSD = v
	}
	return cfg
}

type QuotaStatus struct {
	ChatRemainingToday      int       `json:"chat_remaining_today"`
	ChatLimitToday          int       `json:"chat_limit_today"`
	CascadeMinutesRemaining int       `json:"cascade_minutes_remaining"`
	CascadeMinutesLimit     int       `json:"cascade_minutes_limit"`
	PremiumMinutesRemaining int       `json:"premium_minutes_remaining"`
	PremiumMinutesLimit     int       `json:"premium_minutes_limit"`
	PremiumEnabled          bool      `json:"premium_enabled"`
	FallbackOnly            bool      `json:"fallback_only"`
	ResetAt                 time.Time `json:"reset_at"`
}

type userQuotaUsage struct {
	dayKey         string
	chatCountToday int
	cascadeSeconds int
	premiumSeconds int
	minuteStamps   []time.Time
}

type QuotaTracker struct {
	mu           sync.Mutex
	cfg          QuotaConfig
	now          func() time.Time
	users        map[string]*userQuotaUsage
	monthKey     string
	monthlySpend float64
}

func NewQuotaTracker(cfg QuotaConfig) *QuotaTracker {
	return NewQuotaTrackerWithClock(cfg, time.Now)
}

func NewQuotaTrackerWithClock(cfg QuotaConfig, now func() time.Time) *QuotaTracker {
	if now == nil {
		now = time.Now
	}
	return &QuotaTracker{
		cfg:   cfg,
		now:   now,
		users: make(map[string]*userQuotaUsage),
	}
}

func (q *QuotaTracker) AllowTurn(userID string, mode string) (bool, int, string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := q.now().UTC()
	q.rollMonthLocked(now)

	if q.cfg.MonthlyBudgetUSD > 0 && q.monthlySpend >= q.cfg.MonthlyBudgetUSD*budgetFallbackOnlyRatio {
		return false, secondsUntilNextDay(now), "global_budget_exhausted"
	}

	usage := q.userLocked(userID, now)
	cutoff := now.Add(-time.Minute)
	kept := usage.minuteStamps[:0]
	for _, ts := range usage.minuteStamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	usage.minuteStamps = kept

	if q.cfg.ChatPerMinute > 0 && len(usage.minuteStamps) >= q.cfg.ChatPerMinute {
		retryAfter := int(usage.minuteStamps[0].Add(time.Minute).Sub(now).Seconds()) + 1
		if retryAfter < 1 {
			retryAfter = 1
		}
		return false, retryAfter, "chat_rate_limit_exceeded"
	}

	if q.cfg.ChatPerDay > 0 && usage.chatCountToday >= q.cfg.ChatPerDay {
		return false, secondsUntilNextDay(now), "daily_chat_quota_exceeded"
	}

	if strings.EqualFold(strings.TrimSpace(mode), "cascade") &&
		q.cfg.CascadeMinutesPerDay > 0 &&
		usage.cascadeSeconds >= q.cfg.CascadeMinutesPerDay*60 {
		return false, secondsUntilNextDay(now), "daily_cascade_quota_exceeded"
	}

	usage.minuteStamps = append(usage.minuteStamps, now)
	usage.chatCountToday++
	return true, 0, ""
}

func (q *QuotaTracker) RecordCascadeSeconds(userID string, seconds int) {
	if seconds <= 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	usage := q.userLocked(userID, now)
	usage.cascadeSeconds += seconds
}

func (q *QuotaTracker) AllowPremiumSession(userID string) (bool, int, string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.rollMonthLocked(now)

	if q.cfg.MonthlyBudgetUSD > 0 && q.monthlySpend >= q.cfg.MonthlyBudgetUSD*budgetDisablePremiumRatio {
		return false, secondsUntilNextDay(now), "premium_budget_threshold_reached"
	}

	usage := q.userLocked(userID, now)
	if q.cfg.PremiumMinutesPerDay > 0 && usage.premiumSeconds >= q.cfg.PremiumMinutesPerDay*60 {
		return false, secondsUntilNextDay(now), "daily_premium_quota_exceeded"
	}
	return true, 0, ""
}

func (q *QuotaTracker) RecordPremiumSeconds(userID string, seconds int) {
	if seconds <= 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	usage := q.userLocked(userID, now)
	usage.premiumSeconds += seconds
}

func (q *QuotaTracker) RecordSpendUSD(amount float64) {
	if amount <= 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.rollMonthLocked(now)
	q.monthlySpend += amount
}

func (q *QuotaTracker) Status(userID string) QuotaStatus {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.rollMonthLocked(now)
	usage := q.userLocked(userID, now)

	chatRemaining := maxInt(0, q.cfg.ChatPerDay-usage.chatCountToday)
	cascadeRemaining := maxInt(0, q.cfg.CascadeMinutesPerDay-(usage.cascadeSeconds/60))
	premiumRemaining := maxInt(0, q.cfg.PremiumMinutesPerDay-(usage.premiumSeconds/60))

	premiumEnabled := true
	fallbackOnly := false
	if q.cfg.MonthlyBudgetUSD > 0 {
		if q.monthlySpend >= q.cfg.MonthlyBudgetUSD*budgetDisablePremiumRatio {
			premiumEnabled = false
		}
		if q.monthlySpend >= q.cfg.MonthlyBudgetUSD*budgetFallbackOnlyRatio {
			fallbackOnly = true
		}
	}

	nextDay := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	return QuotaStatus{
		ChatRemainingToday:      chatRemaining,
		ChatLimitToday:          q.cfg.ChatPerDay,
		CascadeMinutesRemaining: cascadeRemaining,
		CascadeMinutesLimit:     q.cfg.CascadeMinutesPerDay,
		PremiumMinutesRemaining: premiumRemaining,
		PremiumMinutesLimit:     q.cfg.PremiumMinutesPerDay,
		PremiumEnabled:          premiumEnabled,
		FallbackOnly:            fallbackOnly,
		ResetAt:                 nextDay,
	}
}

func (q *QuotaTracker) userLocked(userID string, now time.Time) *userQuotaUsage {
	dayKey := now.Format("2006-01-02")
	entry, ok := q.users[userID]
	if !ok {
		entry = &userQuotaUsage{dayKey: dayKey}
		q.users[userID] = entry
		return entry
	}
	if entry.dayKey != dayKey {
		entry.dayKey = dayKey
		entry.chatCountToday = 0
		entry.cascadeSeconds = 0
		entry.premiumSeconds = 0
	}
	return entry
}

func (q *QuotaTracker) rollMonthLocked(now time.Time) {
	monthKey := now.Format("2006-01")
	if q.monthKey != monthKey {
		q.monthKey = monthKey
		q.monthlySpend = 0
	}
}

func secondsUntilNextDay(now time.Time) int {
	nextDay := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	secs := int(nextDay.Sub(now).Seconds())
	if secs < 1 {
		return 1
	}
	return secs
}

func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}
