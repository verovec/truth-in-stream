package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/eval"
	"github.com/verovec/truth-in-stream/backend/internal/service"
)

// TestVideoAnalysisIsReadableByMediaCheck proves cmd/mediacheck reads the real
// response of the analysis endpoint: renaming a field of the wire format would
// otherwise silently turn verdicts into missing ones.
func TestVideoAnalysisIsReadableByMediaCheck(t *testing.T) {
	t.Parallel()
	view := completedAnalysisView(time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC))
	evidence := []domain.SegmentMatch{{Kind: domain.MatchKindEvidence, EvidenceID: "insee:chomage"}}
	view.Events[1].Claims[0].Quote = "claim one as spoken"
	view.Events[2].Verdict.Citations = evidence
	speakers := &fakeVideoSpeakerService{speakers: []domain.VideoSpeaker{{Label: "A", Name: "Marine Le Pen"}}}
	rec, req := analysisRequest(t)
	getVideoAnalysisHandler(&fakeVideoAnalysisService{view: view}, speakers, true)(rec, req.WithContext(adminContext(req.Context())))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	savedAnalysis := filepath.Join(t.TempDir(), "analysis.json")
	if err := os.WriteFile(savedAnalysis, rec.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := eval.LoadAppClaims(savedAnalysis)
	if err != nil {
		t.Fatal(err)
	}
	want := []eval.AppClaim{{
		ID: "c1", Speaker: "Marine Le Pen", Quote: "claim one as spoken", Text: "claim one",
		Verdict: service.VerdictCredible, Evidence: evidence,
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("claims mismatch (-want +got):\n%s", diff)
	}
}
