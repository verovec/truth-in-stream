package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/httpx"
	"github.com/verovec/truth-in-stream/backend/internal/service"
)

// maxCorrectionBytes leaves room for the claim, a 1000-character reason and a long
// source link.
const maxCorrectionBytes = 16 << 10

// ClaimCorrectionService is satisfied by *service.ClaimCorrector.
type ClaimCorrectionService interface {
	Correct(ctx context.Context, videoID string, correction domain.ClaimCorrection) error
	Withdraw(ctx context.Context, videoID, claimKey string) error
}

type claimCorrectionRequest struct {
	ClaimText string `json:"claim_text"`
	Verdict   string `json:"verdict"`
	Reason    string `json:"reason"`
	SourceURL string `json:"source_url"`
}

// claimCorrectionJSON is one correction in the analysis read of an admin.
type claimCorrectionJSON struct {
	ClaimKey  string `json:"claim_key"`
	ClaimText string `json:"claim_text"`
	Verdict   string `json:"verdict"`
	Reason    string `json:"reason"`
	SourceURL string `json:"source_url"`
	Applied   bool   `json:"applied"`
}

func toClaimCorrectionsJSON(listed []service.ListedCorrection) []claimCorrectionJSON {
	corrections := make([]claimCorrectionJSON, 0, len(listed))
	for _, correction := range listed {
		corrections = append(corrections, claimCorrectionJSON{
			ClaimKey:  correction.Key(),
			ClaimText: correction.ClaimText,
			Verdict:   correction.Verdict,
			Reason:    correction.Reason,
			SourceURL: correction.SourceURL,
			Applied:   correction.Applied,
		})
	}
	return corrections
}

func correctClaimHandler(corrections ClaimCorrectionService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request claimCorrectionRequest
		if !decodeJSONBody(w, r, maxCorrectionBytes, &request) {
			return
		}
		err := corrections.Correct(r.Context(), r.PathValue("id"), domain.ClaimCorrection(request))
		if err != nil {
			writeCorrectionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func withdrawClaimCorrectionHandler(corrections ClaimCorrectionService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := corrections.Withdraw(r.Context(), r.PathValue("id"), r.PathValue("claim_key")); err != nil {
			writeCorrectionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeCorrectionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidClaimCorrection):
		httpx.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrVideoAnalysisNotFound):
		httpx.Error(w, http.StatusNotFound, "video has no stored analysis")
	case errors.Is(err, domain.ErrClaimNotFound):
		httpx.Error(w, http.StatusNotFound, "unknown claim")
	default:
		httpx.Error(w, http.StatusInternalServerError, "internal error")
	}
}
