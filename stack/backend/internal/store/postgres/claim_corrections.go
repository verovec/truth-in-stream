package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/store/db"
)

// listClaimCorrections returns the human corrections of a video, oldest first.
func (s *Store) listClaimCorrections(ctx context.Context, videoID uuid.UUID) ([]domain.ClaimCorrection, error) {
	rows, err := s.queries.ListClaimCorrections(ctx, videoID)
	if err != nil {
		return nil, fmt.Errorf("postgres: list claim corrections %s: %w", videoID, err)
	}
	corrections := make([]domain.ClaimCorrection, 0, len(rows))
	for _, row := range rows {
		corrections = append(corrections, domain.ClaimCorrection{
			ClaimText: row.ClaimText,
			Verdict:   row.Verdict,
			Reason:    row.Reason,
			SourceURL: row.SourceUrl,
		})
	}
	return corrections, nil
}

// SaveClaimCorrection stores a correction, replacing the claim's previous one.
func (s *Store) SaveClaimCorrection(ctx context.Context, videoID string, correction domain.ClaimCorrection) error {
	uid, err := uuid.Parse(videoID)
	if err != nil {
		return domain.ErrVideoNotFound
	}
	err = s.queries.SaveClaimCorrection(ctx, db.SaveClaimCorrectionParams{
		VideoID:   uid,
		ClaimKey:  correction.Key(),
		ClaimText: correction.ClaimText,
		Verdict:   correction.Verdict,
		Reason:    correction.Reason,
		SourceUrl: correction.SourceURL,
	})
	if err != nil {
		return fmt.Errorf("postgres: save claim correction of %s: %w", videoID, err)
	}
	return nil
}

// DeleteClaimCorrection succeeds when the correction does not exist.
func (s *Store) DeleteClaimCorrection(ctx context.Context, videoID, claimKey string) error {
	uid, err := uuid.Parse(videoID)
	if err != nil {
		return nil
	}
	if err := s.queries.DeleteClaimCorrection(ctx, db.DeleteClaimCorrectionParams{VideoID: uid, ClaimKey: claimKey}); err != nil {
		return fmt.Errorf("postgres: delete claim correction of %s: %w", videoID, err)
	}
	return nil
}
