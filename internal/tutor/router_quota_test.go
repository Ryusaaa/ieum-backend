package tutor

import (
	"strings"
	"testing"
	"time"
)

func TestCustomPromptTruncatedToMaxRunes(t *testing.T) {
	long := strings.Repeat("가", 350)
	cfg := SandboxConfig{CustomPrompt: "  " + long + "  "}.Normalized()
	if len([]rune(cfg.CustomPrompt)) != maxCustomPromptRunes {
		t.Fatalf("expected %d runes, got %d", maxCustomPromptRunes, len([]rune(cfg.CustomPrompt)))
	}
}

func TestClauseAccumulatorSplittingAndFlush(t *testing.T) {
	acc := NewClauseAccumulator("id")
	var all []ClauseEvent
	all = append(all, acc.Push("안녕하세요! ")...)
	all = append(all, acc.Push("Saya belajar bahasa Korea setiap hari, ")...)
	all = append(all, acc.Push("sangat seru.\nFeedback: Teruskan!")...)
	all = append(all, acc.Flush()...)

	if len(all) != 4 {
		t.Fatalf("expected 4 clauses, got %d (%+v)", len(all), all)
	}
	if all[0].Seq != 1 || all[0].Lang != "ko" || all[0].Text != "안녕하세요!" {
		t.Fatalf("unexpected clause 0: %+v", all[0])
	}
	if all[1].Lang != "id" {
		t.Fatalf("expected id lang on clause 1, got %+v", all[1])
	}
	if all[3].Seq != 4 || all[3].Text != "Feedback: Teruskan!" {
		t.Fatalf("unexpected final clause: %+v", all[3])
	}
}

func TestExtractStructuredCorrection(t *testing.T) {
	full := "안녕하세요! 저는 학교에 가요.\nFeedback: Gunakan partikel 장소 '에' untuk tujuan."
	c := ExtractStructuredCorrection(full, "학교 가요", 2)
	if c == nil {
		t.Fatal("expected structured correction")
	}
	if c.TopikLevel != 2 || c.ExampleKo != "안녕하세요! 저는 학교에 가요." {
		t.Fatalf("unexpected correction: %+v", c)
	}
}

func TestQuotaTrackerRateDayAndBudget(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tracker := NewQuotaTrackerWithClock(QuotaConfig{
		ChatPerMinute:        2,
		ChatPerDay:           3,
		CascadeMinutesPerDay: 30,
		PremiumMinutesPerDay: 5,
		MonthlyBudgetUSD:     10.0,
	}, func() time.Time { return now })

	if ok, _, _ := tracker.AllowTurn("u1", "chat"); !ok {
		t.Fatal("expected turn 1 allowed")
	}
	if ok, _, _ := tracker.AllowTurn("u1", "chat"); !ok {
		t.Fatal("expected turn 2 allowed")
	}
	if ok, retry, reason := tracker.AllowTurn("u1", "chat"); ok || retry <= 0 || reason != "chat_rate_limit_exceeded" {
		t.Fatalf("expected per-minute rate limit, got ok=%v retry=%d reason=%s", ok, retry, reason)
	}

	now = now.Add(65 * time.Second)
	if ok, _, _ := tracker.AllowTurn("u1", "chat"); !ok {
		t.Fatal("expected turn 3 allowed after minute window")
	}
	if ok, _, reason := tracker.AllowTurn("u1", "chat"); ok || reason != "daily_chat_quota_exceeded" {
		t.Fatalf("expected daily limit, got ok=%v reason=%s", ok, reason)
	}

	tracker.RecordSpendUSD(8.5)
	st := tracker.Status("u1")
	if st.PremiumEnabled || st.FallbackOnly {
		t.Fatalf("expected premium disabled at 85%% budget, got %+v", st)
	}

	tracker.RecordSpendUSD(2.0)
	if ok, _, reason := tracker.AllowTurn("u2", "chat"); ok || reason != "global_budget_exhausted" {
		t.Fatalf("expected global budget block at 100%%, got ok=%v reason=%s", ok, reason)
	}
}
