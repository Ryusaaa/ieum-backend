package domain

import (
	"errors"
	"regexp"
	"strings"
)

const (
	MinTopikLevel = 1
	MaxTopikLevel = 6
)

var (
	ErrInvalidAvatarPreset = errors.New("invalid avatar preset")
	ErrInvalidPaletteColor = errors.New("invalid avatar palette color")
	ErrInvalidLanguage     = errors.New("preferred_language must be id, en, or ko")
	ErrInvalidTopikLevel   = errors.New("target_topik_level must be between 1 and 6")
	ErrEmptyDisplayName    = errors.New("display_name is required")
)

var (
	allowedPresets = map[string]bool{
		"default":   true,
		"preset_01": true,
		"preset_02": true,
		"preset_03": true,
	}
	allowedLanguages = map[string]bool{
		"id": true,
		"en": true,
		"ko": true,
	}
	hexColorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

type AvatarConfig struct {
	Base    string            `json:"base"`
	Preset  string            `json:"preset"`
	Palette map[string]string `json:"palette"`
}

type ProfileStats struct {
	Level             int     `json:"level"`
	Exp               int64   `json:"exp"`
	StreakDays        int     `json:"streak_days"`
	LongestStreakDays int     `json:"longest_streak_days"`
	LastStudyDate     *string `json:"last_study_date,omitempty"`
}

type Profile struct {
	UserID            string       `json:"user_id"`
	Username          string       `json:"username"`
	DisplayName       string       `json:"display_name"`
	TargetTopikLevel  int          `json:"target_topik_level"`
	PreferredLanguage string       `json:"preferred_language"`
	AvatarConfig      AvatarConfig `json:"avatar_config"`
	Stats             ProfileStats `json:"stats"`
}

func NormalizeUsername(raw string) string {
	cleaned := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "@")))
	var b strings.Builder
	for _, r := range cleaned {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	res := b.String()
	if res == "" {
		return "learner"
	}
	return res
}

func DefaultAvatarConfig() AvatarConfig {
	return AvatarConfig{
		Base:   "default",
		Preset: "preset_01",
		Palette: map[string]string{
			"background": "#26346E",
			"accent":     "#F7D46E",
		},
	}
}

func ValidateProfileInput(
	displayName string,
	targetTopikLevel int,
	preferredLanguage string,
	avatar AvatarConfig,
) error {
	if strings.TrimSpace(displayName) == "" {
		return ErrEmptyDisplayName
	}
	if targetTopikLevel < MinTopikLevel || targetTopikLevel > MaxTopikLevel {
		return ErrInvalidTopikLevel
	}
	if !allowedLanguages[preferredLanguage] {
		return ErrInvalidLanguage
	}
	if !allowedPresets[avatar.Preset] {
		return ErrInvalidAvatarPreset
	}
	for _, hex := range avatar.Palette {
		if !hexColorPattern.MatchString(hex) {
			return ErrInvalidPaletteColor
		}
	}
	return nil
}
