package domain

import "errors"

var (
	ErrInvalidTopikSection = errors.New("section must be listening, reading, or writing")
	ErrInvalidAttemptScore = errors.New("correct_count must be between 0 and total_questions")
)

var allowedSections = map[string]bool{
	"listening": true,
	"reading":   true,
	"writing":   true,
}

type TopikAttemptInput struct {
	Section         string `json:"section"`
	TopikLevel      int    `json:"topik_level"`
	TotalQuestions  int    `json:"total_questions"`
	CorrectCount    int    `json:"correct_count"`
	DurationSeconds int    `json:"duration_seconds"`
}

func ValidateTopikAttempt(in TopikAttemptInput) error {
	if !allowedSections[in.Section] {
		return ErrInvalidTopikSection
	}
	if in.TopikLevel < MinTopikLevel || in.TopikLevel > MaxTopikLevel {
		return ErrInvalidTopikLevel
	}
	if in.TotalQuestions <= 0 || in.CorrectCount < 0 || in.CorrectCount > in.TotalQuestions {
		return ErrInvalidAttemptScore
	}
	return nil
}

func ScorePercent(correctCount int, totalQuestions int) int {
	if totalQuestions <= 0 {
		return 0
	}
	return (correctCount * 100) / totalQuestions
}
