package service

import (
	"context"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

type ProfileService struct {
	store AuthStore
}

func NewProfileService(store AuthStore) *ProfileService {
	return &ProfileService{store: store}
}

func (s *ProfileService) Get(ctx context.Context, userID string) (domain.Profile, error) {
	return s.store.GetProfile(ctx, userID)
}

func (s *ProfileService) Update(ctx context.Context, profile domain.Profile) (domain.Profile, error) {
	if err := domain.ValidateProfileInput(
		profile.DisplayName,
		profile.TargetTopikLevel,
		profile.PreferredLanguage,
		profile.AvatarConfig,
	); err != nil {
		return domain.Profile{}, err
	}
	return s.store.UpdateProfile(ctx, profile)
}
