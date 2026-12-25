package eval

import (
	"strings"
	"testing"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

func claimJudged(id, verdict string, evidence ...domain.SegmentMatch) *AppClaim {
	return &AppClaim{ID: id, Text: "app wording", Verdict: verdict, Evidence: evidence}
}

func TestMediaPairOutcome(t *testing.T) {
	t.Parallel()
	tests := []struct {
		rating string
		claim  *AppClaim
		want   mediaOutcome
	}{
		{rating: "vrai", claim: claimJudged("c1", verify.VerdictCredible), want: outcomeTrueCredible},
		{rating: "vrai", claim: claimJudged("c1", verify.VerdictDisputed), want: outcomeTrueDisputed},
		{rating: "faux", claim: claimJudged("c1", verify.VerdictCredible), want: outcomeFalseCredible},
		{rating: "faux", claim: claimJudged("c1", verify.VerdictDisputed), want: outcomeFalseDisputed},
		{rating: "vrai", claim: claimJudged("c1", verify.VerdictUnverifiable), want: outcomeUndecided},
		{rating: "vrai", claim: claimJudged("c1", ""), want: outcomeUndecided},
		{rating: "vrai", claim: nil, want: outcomeNoClaim},
		{rating: "à nuancer", claim: claimJudged("c1", verify.VerdictCredible), want: outcomeUnsettled},
	}
	for _, tc := range tests {
		pair := MediaPair{Statement: ratedStatement("s", "text", tc.rating), Claim: tc.claim}
		if got := pair.outcome(); got != tc.want {
			t.Errorf("rated %q, claim %+v: outcome = %q, want %q", tc.rating, tc.claim, got, tc.want)
		}
	}
}

func TestFormatMediaReport(t *testing.T) {
	t.Parallel()
	insee := evidenceFrom(domain.MatchKindEvidence, "https://www.insee.fr/1")
	pairs := []MediaPair{
		{Statement: ratedStatement("agrees", "a", "vrai"), Claim: claimJudged("c1", verify.VerdictCredible, insee)},
		{Statement: ratedStatement("agrees-from-corpus", "b", "faux"), Claim: claimJudged("c2", verify.VerdictDisputed, evidenceFrom(domain.MatchKindClaim, ""))},
		{Statement: ratedStatement("agrees-from-outlet", "f", "faux"), Claim: claimJudged("c6", verify.VerdictDisputed, evidenceFrom(domain.MatchKindEvidence, "https://www.rtbf.be/other"))},
		{Statement: ratedStatement("disagrees", "c", "faux"), Claim: claimJudged("c3", verify.VerdictCredible, insee)},
		{Statement: ratedStatement("disagrees-on-truth", "e", "vrai"), Claim: claimJudged("c5", verify.VerdictDisputed, insee)},
		{Statement: ratedStatement("missed", "d", "faux"), Claim: nil},
	}
	claims := []AppClaim{{ID: "c1", Text: "app wording"}, {ID: "c4", Speaker: "Mme Le Pen", Quote: "spoken words", Text: "other wording"}}
	reference := MediaReference{Debate: "Débat", Date: "2022-04-20"}
	for _, pair := range pairs {
		reference.Statements = append(reference.Statements, pair.Statement)
	}
	report := FormatMediaReport(reference, pairs, claims)
	for _, want := range []string{
		"WARNING: no claim comes from a voice named \"Marine Le Pen\"",
		"6 statements checked by the media:",
		"  1 without a matching claim",
		"  1 false, shown as credible",
		"all verdicts: 3 of 5 (60.0%); always answering credible: 2 of 5",
		"not citing the curated corpus or these outlets: 1 of 3 (33.3%); always answering credible: 2 of 3",
		"[agrees-from-corpus] false, shown as disputed",
		"  cites the curated corpus or one of these outlets\n\n[agrees-from-outlet]",
		"  cites the curated corpus or one of these outlets\n\n[disagrees]",
		"  app: [c1] unnamed voice: app wording (credible)\n  cites: https://www.insee.fr/1",
		"Claims paired with no statement, among them those of a voice unnamed or named differently:\n  [c4] Mme Le Pen: other wording (no verdict); said: \"spoken words\"\n",
	} {
		if count := strings.Count(report, want); count != 1 {
			t.Errorf("report says %q %d times, want once:\n%s", want, count, report)
		}
	}
}

func TestFormatMediaReportFlagsSharedClaim(t *testing.T) {
	t.Parallel()
	const warning = "this claim is paired with several statements: check that it fits each"
	merged := claimJudged("c1", verify.VerdictCredible)
	pairs := []MediaPair{
		{Statement: ratedStatement("vote", "a", "vrai"), Claim: merged},
		{Statement: ratedStatement("position", "b", "vrai"), Claim: merged},
		{Statement: ratedStatement("other", "c", "vrai"), Claim: claimJudged("c2", verify.VerdictCredible)},
	}
	report := FormatMediaReport(MediaReference{}, pairs, nil)
	if count := strings.Count(report, warning); count != 2 {
		t.Errorf("%d pairs flagged, want 2:\n%s", count, report)
	}
}
