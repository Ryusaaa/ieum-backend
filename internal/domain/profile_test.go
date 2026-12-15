package domain

import (
	"errors"
	"testing"
)

func TestValidateProfileInput(t *testing.T) {
	validAvatar := DefaultAvatarConfig()
	tests := []struct {
		name      string
		display   string
		topik     int
		lang      string
		avatar    AvatarConfig
		wantError error
	}{
		{"valid indonesian profile", "Sari", 2, "id", validAvatar, nil},
		{"valid english profile", "Alex", 4, "en", validAvatar, nil},
		{"valid korean profile", "민지", 6, "ko", validAvatar, nil},
		{"empty display name", "  ", 1, "id", validAvatar, ErrEmptyDisplayName},
		{"topik too low", "Sari", 0, "id", validAvatar, ErrInvalidTopikLevel},
		{"topik too high", "Sari", 7, "id", validAvatar, ErrInvalidTopikLevel},
		{"unsupported language", "Sari", 1, "ja", validAvatar, ErrInvalidLanguage},
		{
			"unknown avatar preset",
			"Sari",
			1,
			"id",
			AvatarConfig{Base: "default", Preset: "preset_99", Palette: validAvatar.Palette},
			ErrInvalidAvatarPreset,
		},
		{
			"invalid hex color",
			"Sari",
			1,
			"id",
			AvatarConfig{Base: "default", Preset: "preset_01", Palette: map[string]string{"accent": "red"}},
			ErrInvalidPaletteColor,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateProfileInput(tc.display, tc.topik, tc.lang, tc.avatar)
			if !errors.Is(err, tc.wantError) {
				t.Fatalf("got err = %v, want %v", err, tc.wantError)
			}
		})
	}
}
