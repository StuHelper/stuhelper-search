package search

import (
	"context"
	"time"

	"github.com/StuHelper/stuhelper-search/internal/activityday"
)

type activityWindowVerifier interface {
	VerifiedActivityWindow(context.Context, time.Time, time.Time) (bool, error)
}

// VerifiedHeatWindowDays reports the deployed range only when the current
// Beijing dates are covered by a completed projection rebuild.
func (s *Service) VerifiedHeatWindowDays(ctx context.Context) (int, error) {
	repo, ok := s.repo.(activityWindowVerifier)
	if !ok {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.config.QueryTimeout)
	defer cancel()
	from, to := activityday.Window(s.config.Now(), s.windowDays)
	verified, err := repo.VerifiedActivityWindow(ctx, from, to)
	if err != nil || !verified {
		return 0, err
	}
	return s.windowDays, nil
}
