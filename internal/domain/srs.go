package domain

import (
	"errors"
	"math"
	"time"
)

const (
	MinEaseFactor     = 1.3
	DefaultEaseFactor = 2.5
	PassingGrade      = 3
	MinGrade          = 0
	MaxGrade          = 5
)

var ErrInvalidGrade = errors.New("grade must be between 0 and 5")

type CardState struct {
	EaseFactor   float64   `json:"ease_factor"`
	IntervalDays int       `json:"interval_days"`
	Repetitions  int       `json:"repetitions"`
	DueAt        time.Time `json:"due_at"`
}

type Scheduler interface {
	Schedule(current CardState, grade int, reviewedAt time.Time) (CardState, error)
}

type SM2Scheduler struct{}

func (SM2Scheduler) Schedule(current CardState, grade int, reviewedAt time.Time) (CardState, error) {
	if grade < MinGrade || grade > MaxGrade {
		return CardState{}, ErrInvalidGrade
	}
	ease := current.EaseFactor
	if ease < MinEaseFactor {
		ease = DefaultEaseFactor
	}

	var reps int
	var interval int
	if grade < PassingGrade {
		reps = 0
		interval = 1
	} else {
		reps = current.Repetitions + 1
		switch current.Repetitions {
		case 0:
			interval = 1
		case 1:
			interval = 6
		default:
			interval = int(math.Round(float64(current.IntervalDays) * ease))
		}
	}

	delta := 0.1 - float64(MaxGrade-grade)*(0.08+float64(MaxGrade-grade)*0.02)
	nextEase := math.Max(MinEaseFactor, ease+delta)
	return CardState{
		EaseFactor:   math.Round(nextEase*1000) / 1000,
		IntervalDays: interval,
		Repetitions:  reps,
		DueAt:        reviewedAt.UTC().Add(time.Duration(interval) * 24 * time.Hour),
	}, nil
}
