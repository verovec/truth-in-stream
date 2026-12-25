package postgres

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

func claimCorrection(claimText, verdict string) domain.ClaimCorrection {
	return domain.ClaimCorrection{
		ClaimText: claimText,
		Verdict:   verdict, Reason: "La série officielle dit le contraire.", SourceURL: "https://example.org/serie",
	}
}

func TestClaimCorrectionsSaveReplaceAndDelete(t *testing.T) {
	store := setupStore(t)
	ctx := t.Context()
	video := createVideoForAnalysis(ctx, t, store, "videos/corrections-1.mp4", domain.VideoStatusReady)

	disputed := claimCorrection("Le chômage a baissé.", "disputed")
	unverifiable := claimCorrection("La dette a doublé.", "unverifiable")
	for _, correction := range []domain.ClaimCorrection{unverifiable, disputed} {
		if err := store.SaveClaimCorrection(ctx, video.ID, correction); err != nil {
			t.Fatalf("SaveClaimCorrection: %v", err)
		}
	}
	credible := domain.ClaimCorrection{
		ClaimText: "le chômage  a baissé.", Verdict: "credible", Reason: "Une autre série.", SourceURL: "https://example.org/autre",
	}
	if err := store.SaveClaimCorrection(ctx, video.ID, credible); err != nil {
		t.Fatalf("SaveClaimCorrection (replace): %v", err)
	}
	assertClaimCorrections(t, store, video.ID, unverifiable, credible)

	if err := store.DeleteClaimCorrection(ctx, video.ID, domain.ClaimKey(credible.ClaimText)); err != nil {
		t.Fatalf("DeleteClaimCorrection: %v", err)
	}
	assertClaimCorrections(t, store, video.ID, unverifiable)

	if err := store.DeleteClaimCorrection(ctx, video.ID, domain.ClaimKey(credible.ClaimText)); err != nil {
		t.Errorf("deleting twice = %v, want no error", err)
	}
}

func TestClaimCorrectionsSurviveAReanalysisAndFollowTheVideo(t *testing.T) {
	store := setupStore(t)
	ctx := t.Context()
	video := createVideoForAnalysis(ctx, t, store, "videos/corrections-2.mp4", domain.VideoStatusReady)
	correction := claimCorrection("Le chômage a baissé.", "credible")
	if err := store.SaveClaimCorrection(ctx, video.ID, correction); err != nil {
		t.Fatalf("SaveClaimCorrection: %v", err)
	}

	for range 2 {
		if _, err := store.CompleteVideoAnalysis(ctx, analysisFor(video.ID, `[{"Kind":"subtitle"}]`)); err != nil {
			t.Fatalf("CompleteVideoAnalysis: %v", err)
		}
	}
	analysis, err := store.GetVideoAnalysis(ctx, video.ID)
	if err != nil {
		t.Fatalf("GetVideoAnalysis: %v", err)
	}
	if diff := cmp.Diff([]domain.ClaimCorrection{correction}, analysis.Corrections); diff != "" {
		t.Errorf("corrections read with the analysis mismatch (-want +got):\n%s", diff)
	}

	if err := store.DeleteVideo(ctx, video.ID); err != nil {
		t.Fatalf("DeleteVideo: %v", err)
	}
	assertClaimCorrections(t, store, video.ID)
}

func TestGetVideoAnalysisFailsWhenCorrectionsAreUnreadable(t *testing.T) {
	store := setupStore(t)
	ctx := t.Context()
	video := createVideoForAnalysis(ctx, t, store, "videos/corrections-3.mp4", domain.VideoStatusReady)
	if _, err := store.CompleteVideoAnalysis(ctx, analysisFor(video.ID, `[{"Kind":"subtitle"}]`)); err != nil {
		t.Fatalf("CompleteVideoAnalysis: %v", err)
	}
	if _, err := store.pool.Exec(ctx, "DROP TABLE claim_corrections"); err != nil {
		t.Fatalf("drop the corrections: %v", err)
	}
	if _, err := store.GetVideoAnalysis(ctx, video.ID); err == nil {
		t.Error("the analysis was read without its corrections")
	}
}

func assertClaimCorrections(t *testing.T, store *Store, videoID string, want ...domain.ClaimCorrection) {
	t.Helper()
	got, err := store.listClaimCorrections(t.Context(), uuid.MustParse(videoID))
	if err != nil {
		t.Fatalf("listClaimCorrections: %v", err)
	}
	if len(want) == 0 && len(got) == 0 {
		return
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("corrections mismatch (-want +got):\n%s", diff)
	}
}
