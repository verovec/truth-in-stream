package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

const maxCorrectionReasonRunes = 1000

var correctionVerdicts = []string{VerdictCredible, VerdictDisputed, VerdictUnverifiable}

// claimCorrectionStore is satisfied by *postgres.Store.
type claimCorrectionStore interface {
	SaveClaimCorrection(ctx context.Context, videoID string, correction domain.ClaimCorrection) error
	DeleteClaimCorrection(ctx context.Context, videoID, claimKey string) error
}

// ClaimCorrector lets a human replace the verdict of a claim in an analyzed
// video. It only records the decision: StoredAnalysisReader applies it.
type ClaimCorrector struct {
	analyses    storedEventsSource
	corrections claimCorrectionStore
}

// NewClaimCorrector refuses a missing dependency.
func NewClaimCorrector(analyses storedEventsSource, corrections claimCorrectionStore) (*ClaimCorrector, error) {
	if analyses == nil {
		return nil, errors.New("service: claim corrector: stored analysis source is required")
	}
	if corrections == nil {
		return nil, errors.New("service: claim corrector: correction store is required")
	}
	return &ClaimCorrector{analyses: analyses, corrections: corrections}, nil
}

// Correct records a human verdict on one claim, replacing any earlier one. It
// fails with domain.ErrInvalidClaimCorrection, domain.ErrVideoAnalysisNotFound
// or domain.ErrClaimNotFound.
func (c *ClaimCorrector) Correct(ctx context.Context, videoID string, correction domain.ClaimCorrection) error {
	correction.Reason = strings.TrimSpace(correction.Reason)
	correction.SourceURL = strings.TrimSpace(correction.SourceURL)
	if err := validateCorrection(correction); err != nil {
		return err
	}
	events, err := c.analyses.StoredEvents(ctx, videoID)
	if err != nil {
		return fmt.Errorf("service: reading the claims of %q: %w", videoID, err)
	}
	if !claimKeys(events)[correction.Key()] {
		return domain.ErrClaimNotFound
	}
	return c.corrections.SaveClaimCorrection(ctx, videoID, correction)
}

// Withdraw deletes a correction, which restores the pipeline's verdict. It succeeds
// when there is nothing to withdraw.
func (c *ClaimCorrector) Withdraw(ctx context.Context, videoID, claimKey string) error {
	return c.corrections.DeleteClaimCorrection(ctx, videoID, claimKey)
}

// validateCorrection holds a human to the rule the pipeline follows: a credible
// or disputed verdict rests on a source. A reason is always required.
func validateCorrection(correction domain.ClaimCorrection) error {
	hasSource := correction.SourceURL != ""
	switch {
	case !slices.Contains(correctionVerdicts, correction.Verdict):
		return invalidCorrection("verdict must be credible, disputed or unverifiable")
	case correction.Reason == "":
		return invalidCorrection("a reason is required")
	case strings.ContainsRune(correction.Reason, 0):
		return invalidCorrection("the reason contains a null character")
	case utf8.RuneCountInString(correction.Reason) > maxCorrectionReasonRunes:
		return invalidCorrection(fmt.Sprintf("the reason exceeds %d characters", maxCorrectionReasonRunes))
	case !hasSource && correction.Verdict != VerdictUnverifiable:
		return invalidCorrection("a credible or disputed verdict needs a source")
	case hasSource && webPageHost(correction.SourceURL) == "":
		return invalidCorrection("the source must be an http or https link without a password")
	default:
		return nil
	}
}

func invalidCorrection(problem string) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidClaimCorrection, problem)
}

// webPageHost is the host of a link that is safe to show to every reader, or ""
// when rawURL is not one. A link holding credentials is not.
func webPageHost(rawURL string) string {
	page, err := url.Parse(rawURL)
	if err != nil || page.User != nil {
		return ""
	}
	if page.Scheme != "http" && page.Scheme != "https" {
		return ""
	}
	return page.Hostname()
}
