package domain

type StudySummary struct {
	Level             int   `json:"level"`
	Exp               int64 `json:"exp"`
	StreakDays        int   `json:"streak_days"`
	LongestStreakDays int   `json:"longest_streak_days"`
	TotalCards        int   `json:"total_cards"`
	DueCards          int   `json:"due_cards"`
	MasteredCards     int   `json:"mastered_cards"`
	TopikAttempts     int   `json:"topik_attempts"`
	AvgTopikScore     int   `json:"avg_topik_score"`
	ReadinessPercent  int   `json:"readiness_percent"`
}

func ComputeReadinessPercent(masteredCards int, totalCards int, avgTopikScore int) int {
	vocabRatio := 0
	if totalCards > 0 {
		vocabRatio = (masteredCards * 100) / totalCards
	}
	readiness := (vocabRatio + avgTopikScore) / 2
	if readiness < 0 {
		return 0
	}
	if readiness > 100 {
		return 100
	}
	return readiness
}
