package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

// fakeCorrectionStore keeps corrections in memory.
type fakeCorrectionStore struct {
	videoID     string
	corrections []domain.ClaimCorrection
}

func (f *fakeCorrectionStore) SaveClaimCorrection(_ context.Context, videoID string, correction domain.ClaimCorrection) error {
	f.videoID = videoID
	f.corrections = append(f.corrections, correction)
	return nil
}

func (f *fakeCorrectionStore) DeleteClaimCorrection(context.Context, string, string) error {
	return nil
}

func newTestCorrector(t *testing.T, analyses fakeStoredEvents, store *fakeCorrectionStore) *ClaimCorrector {
	t.Helper()
	corrector, err := NewClaimCorrector(analyses, store)
	if err != nil {
		t.Fatalf("NewClaimCorrector: %v", err)
	}
	return corrector
}

func TestClaimCorrectorCorrectStoresTheClaimText(t *testing.T) {
	t.Parallel()
	store := &fakeCorrectionStore{}
	corrector := newTestCorrector(t, fakeStoredEvents{events: twoClaimEvents()}, store)

	err := corrector.Correct(t.Context(), "v1", domain.ClaimCorrection{
		ClaimText: unemploymentClaim, Verdict: VerdictCredible, Reason: "  human reason ", SourceURL: " https://www.insee.fr/fr/statistiques/1 ",
	})
	if err != nil {
		t.Fatalf("Correct: %v", err)
	}
	want := []domain.ClaimCorrection{correctionOf(unemploymentClaim, VerdictCredible)}
	if diff := cmp.Diff(want, store.corrections); diff != "" {
		t.Errorf("stored correction mismatch (-want +got):\n%s", diff)
	}
	if store.videoID != "v1" {
		t.Errorf("stored for video %q, want v1", store.videoID)
	}
}

func TestClaimCorrectorCorrectCountsTheReasonInCharacters(t *testing.T) {
	t.Parallel()
	corrector := newTestCorrector(t, fakeStoredEvents{events: twoClaimEvents()}, &fakeCorrectionStore{})
	longest := domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictUnverifiable, Reason: strings.Repeat("é", maxCorrectionReasonRunes)}
	if err := corrector.Correct(t.Context(), "v1", longest); err != nil {
		t.Errorf("a reason of exactly the maximum length was refused: %v", err)
	}
}

func TestClaimCorrectorCorrectRejects(t *testing.T) {
	t.Parallel()
	analyzed := fakeStoredEvents{events: twoClaimEvents()}
	const source = "https://example.org/page"
	tests := []struct {
		name       string
		analyses   fakeStoredEvents
		correction domain.ClaimCorrection
		want       error
	}{
		{name: "unknown verdict", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: "true", Reason: "r", SourceURL: source}, want: domain.ErrInvalidClaimCorrection},
		{name: "blank reason", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictCredible, Reason: "  ", SourceURL: source}, want: domain.ErrInvalidClaimCorrection},
		{name: "reason too long", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictCredible, Reason: strings.Repeat("é", maxCorrectionReasonRunes+1), SourceURL: source}, want: domain.ErrInvalidClaimCorrection},
		{name: "credible without a source", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictCredible, Reason: "r"}, want: domain.ErrInvalidClaimCorrection},
		{name: "source that is not a web page", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictCredible, Reason: "r", SourceURL: "javascript:alert(1)"}, want: domain.ErrInvalidClaimCorrection},
		{name: "unverifiable with a source that is not a web page", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictUnverifiable, Reason: "r", SourceURL: "ftp://example.org"}, want: domain.ErrInvalidClaimCorrection},
		{name: "null character in the reason", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictUnverifiable, Reason: "a\x00b"}, want: domain.ErrInvalidClaimCorrection},
		{name: "claim absent from the current analysis", analyses: analyzed, correction: domain.ClaimCorrection{ClaimText: "Une phrase d'une autre analyse.", Verdict: VerdictUnverifiable, Reason: "r"}, want: domain.ErrClaimNotFound},
		{name: "video never analyzed", analyses: fakeStoredEvents{err: domain.ErrVideoAnalysisNotFound}, correction: domain.ClaimCorrection{ClaimText: unemploymentClaim, Verdict: VerdictUnverifiable, Reason: "r"}, want: domain.ErrVideoAnalysisNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeCorrectionStore{}
			err := newTestCorrector(t, tc.analyses, store).Correct(t.Context(), "v1", tc.correction)
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			if len(store.corrections) != 0 {
				t.Errorf("a rejected correction was stored: %+v", store.corrections)
			}
		})
	}
}

func TestWebPageHost(t *testing.T) {
	t.Parallel()
	for rawURL, want := range map[string]string{
		"https://www.insee.fr/page":     "www.insee.fr",
		"HTTP://www.insee.fr:8080/page": "www.insee.fr",
		"https://:443/page":             "",
		"https://user:secret@insee.fr":  "",
		"ftp://example.org":             "",
		"javascript:alert(1)":           "",
		"www.insee.fr":                  "",
	} {
		if got := webPageHost(rawURL); got != want {
			t.Errorf("webPageHost(%q) = %q, want %q", rawURL, got, want)
		}
	}
}
