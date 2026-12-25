package eval

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

func TestLoadAppClaims(t *testing.T) {
	t.Parallel()
	const analysis = `{
		"analysis_status": "complete",
		"speakers": [{"label": "A", "name": "Marine Le Pen"}],
		"frames": [
			{"type": "subtitle", "id": "s1", "speaker": "A", "text": "La taxe carbone et le chômage."},
			{"type": "subtitle", "id": "s2", "text": "Bien."},
			{"type": "claims", "id": "u1", "segment_ids": ["s2", "s1"], "claims": [
				{"claim_id": "c1", "quote": "la taxe carbone", "text": "La taxe carbone"},
				{"claim_id": "c2", "text": "Le chômage"}
			]},
			{"type": "claim_result", "claim_id": "c1", "status": "checking"},
			{"type": "claim_result", "claim_id": "c1", "status": "verified", "verdict": "unverifiable"},
			{"type": "claim_result", "claim_id": "c1", "status": "verified", "verdict": "disputed", "matches": [{"kind": "evidence", "evidence_id": "insee:1"}]},
			{"type": "claim_result", "claim_id": "c1", "status": "error"},
			{"type": "claim_result", "claim_id": "c2", "status": "unchecked"}
		]
	}`
	got, err := LoadAppClaims(writeJSON(t, analysis))
	if err != nil {
		t.Fatal(err)
	}
	want := []AppClaim{
		{ID: "c1", Speaker: lePen, Quote: "la taxe carbone", Text: "La taxe carbone", Verdict: verify.VerdictDisputed, Evidence: []domain.SegmentMatch{{Kind: domain.MatchKindEvidence, EvidenceID: "insee:1"}}},
		{ID: "c2", Speaker: lePen, Text: "Le chômage"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("claims mismatch (-want +got):\n%s", diff)
	}
}

func TestLoadAppClaimsAcceptsUndecidedAnalysis(t *testing.T) {
	t.Parallel()
	const analysis = `{"analysis_status": "complete", "frames": [
		{"type": "claims", "claims": [{"claim_id": "c1", "text": "La taxe carbone"}]},
		{"type": "claim_result", "claim_id": "c1", "verdict": "unverifiable"}
	]}`
	if _, err := LoadAppClaims(writeJSON(t, analysis)); err != nil {
		t.Errorf("an unverifiable verdict has no evidence to show: %v", err)
	}
}

func TestLoadAppClaimsRejects(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ analysis, wantErr string }{
		"analysis running again": {
			analysis: `{"analysis_status": "analysing", "frames": [{"type": "claims", "claims": [{"claim_id": "c1", "text": "La taxe carbone"}]}]}`,
			wantErr:  `status "analysing"`,
		},
		"no claim": {
			analysis: `{"analysis_status": "complete"}`,
			wantErr:  "holds no claim",
		},
		"hidden evidence": {
			analysis: `{"analysis_status": "complete", "frames": [
				{"type": "claims", "claims": [{"claim_id": "c1", "text": "La taxe carbone"}]},
				{"type": "claim_result", "claim_id": "c1", "verdict": "disputed"}
			]}`,
			wantErr: "hides the evidence",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := LoadAppClaims(writeJSON(t, tc.analysis))
			assertErrorSays(t, err, tc.wantErr)
		})
	}
}

func evidenceFrom(kind domain.MatchKind, sourceURL string) domain.SegmentMatch {
	return domain.SegmentMatch{Kind: kind, Sources: []domain.Source{{URL: sourceURL}}}
}

func TestMayRepeatMedia(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		evidence []domain.SegmentMatch
		want     bool
	}{
		"no evidence":         {evidence: nil, want: false},
		"official source":     {evidence: []domain.SegmentMatch{evidenceFrom(domain.MatchKindEvidence, "https://www.insee.fr/1")}, want: false},
		"curated corpus":      {evidence: []domain.SegmentMatch{evidenceFrom(domain.MatchKindClaim, "https://www.insee.fr/1")}, want: true},
		"compared outlet":     {evidence: []domain.SegmentMatch{evidenceFrom(domain.MatchKindEvidence, "https://rtbf.be/other")}, want: true},
		"outlet's other site": {evidence: []domain.SegmentMatch{evidenceFrom(domain.MatchKindEvidence, "https://FactCheck.AFP.com/doc")}, want: true},
		"source with no url":  {evidence: []domain.SegmentMatch{evidenceFrom(domain.MatchKindEvidence, "")}, want: false},
	} {
		claim := AppClaim{Evidence: tc.evidence}
		if got := claim.mayRepeatMedia([]string{"afp.com", "rtbf.be"}); got != tc.want {
			t.Errorf("%s: mayRepeatMedia = %t, want %t", name, got, tc.want)
		}
	}
}

func TestCitedPages(t *testing.T) {
	t.Parallel()
	claim := AppClaim{Evidence: []domain.SegmentMatch{
		{Article: &domain.Article{URL: "https://fr.wikipedia.org/wiki/Chomage"}},
		{Article: &domain.Article{}},
		evidenceFrom(domain.MatchKindEvidence, "https://www.insee.fr/1"),
		evidenceFrom(domain.MatchKindEvidence, "https://www.insee.fr/1"),
		evidenceFrom(domain.MatchKindEvidence, ""),
	}}
	want := []string{"https://fr.wikipedia.org/wiki/Chomage", "https://www.insee.fr/1"}
	if diff := cmp.Diff(want, claim.citedPages()); diff != "" {
		t.Errorf("cited pages mismatch (-want +got):\n%s", diff)
	}
}
