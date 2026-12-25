package service

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

const (
	unemploymentClaim = "Le chômage a baissé de deux points."
	debtClaim         = "La dette a doublé."
)

// twoClaimEvents is a stored analysis where one speaker makes two claims: the
// first judged disputed with a framing flag, the second never checked.
func twoClaimEvents() []LiveEvent {
	speech := domain.Segment{Speaker: "A", Start: 10 * time.Second, End: 20 * time.Second, Text: "Le chômage a baissé et la dette a doublé."}
	return []LiveEvent{
		{Kind: LiveEventSubtitle, ID: "s1", Segment: speech},
		{Kind: LiveEventClaims, ID: "s1", Segment: speech, Claims: []AtomicClaim{
			{ClaimID: "s1-0", Text: unemploymentClaim},
			{ClaimID: "s1-1", Text: debtClaim},
		}},
		{
			Kind: LiveEventResult, ID: "s1", Segment: speech, ClaimID: "s1-0", ClaimStatus: ClaimStatusVerified, Source: SourceVerified,
			Verdict: &VerifiedVerdict{Verdict: VerdictDisputed, Rationale: "pipeline reason", Flags: []string{FlagCherryPicked}},
		},
		{Kind: LiveEventSpeakerTally, SpeakerTally: &SpeakerTally{Speaker: "A", Disputed: 1, MisleadingFraming: 1}},
		{Kind: LiveEventResult, ID: "s1", Segment: speech, ClaimID: "s1-1", ClaimStatus: ClaimStatusUnchecked},
	}
}

func correctionOf(claimText, verdict string) domain.ClaimCorrection {
	return domain.ClaimCorrection{
		ClaimText: claimText,
		Verdict:   verdict, Reason: "human reason", SourceURL: "https://www.insee.fr/fr/statistiques/1",
	}
}

func TestApplyCorrectionsAppendsTheHumanVerdictAndTallies(t *testing.T) {
	t.Parallel()
	events := twoClaimEvents()
	got := applyCorrections(events, []domain.ClaimCorrection{correctionOf(unemploymentClaim, VerdictCredible)})

	want := append(twoClaimEvents(),
		LiveEvent{
			Kind: LiveEventResult, ID: "s1", Segment: events[1].Segment, ClaimID: "s1-0", ClaimStatus: ClaimStatusVerified, Source: SourceHuman,
			Verdict: &VerifiedVerdict{
				Verdict: VerdictCredible, Rationale: "human reason",
				Citations: []domain.SegmentMatch{{
					Kind: domain.MatchKindEvidence, EvidenceID: "attribution:www.insee.fr:0",
					Sources: []domain.Source{{Title: "www.insee.fr", URL: "https://www.insee.fr/fr/statistiques/1"}},
				}},
			},
		},
		LiveEvent{Kind: LiveEventSpeakerTally, SpeakerTally: &SpeakerTally{Speaker: "A", Credible: 1}},
	)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("corrected events mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(twoClaimEvents(), events); diff != "" {
		t.Errorf("the stored events were modified (-want +got):\n%s", diff)
	}
}

func TestApplyCorrectionsMovesTheCounts(t *testing.T) {
	t.Parallel()
	type counts struct{ total, credible, disputed, unverifiable int }
	tests := []struct {
		name        string
		corrections []domain.ClaimCorrection
		want        counts
	}{
		{name: "no correction", want: counts{total: 2, disputed: 1}},
		{
			name:        "a judged claim changes bucket",
			corrections: []domain.ClaimCorrection{correctionOf(unemploymentClaim, VerdictCredible)},
			want:        counts{total: 2, credible: 1},
		},
		{
			name:        "an unchecked claim gains a verdict",
			corrections: []domain.ClaimCorrection{correctionOf(debtClaim, VerdictDisputed)},
			want:        counts{total: 2, disputed: 2},
		},
		{
			name:        "a correction of a claim that is not there changes nothing",
			corrections: []domain.ClaimCorrection{correctionOf("La dette a triplé.", VerdictCredible)},
			want:        counts{total: 2, disputed: 1},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got counts
			got.total, got.credible, got.disputed, got.unverifiable = countClaimVerdicts(applyCorrections(twoClaimEvents(), tc.corrections))
			if got != tc.want {
				t.Errorf("counts = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestApplyCorrectionsCountsAUnitThatOpensOnAnUnknownSpeaker(t *testing.T) {
	t.Parallel()
	opening := domain.Segment{Text: "Alors."}
	events := []LiveEvent{
		{Kind: LiveEventSubtitle, ID: "s1", Segment: opening},
		{Kind: LiveEventSubtitle, ID: "s2", Segment: domain.Segment{Speaker: "A", Text: "Le chômage a baissé et la dette a doublé."}},
		{Kind: LiveEventClaims, ID: "s1", Segment: opening, SegmentIDs: []string{"s1", "s2"}, Claims: []AtomicClaim{
			{ClaimID: "s1-0", Text: unemploymentClaim},
			{ClaimID: "s1-1", Text: debtClaim},
		}},
		{Kind: LiveEventResult, ID: "s1", Segment: opening, ClaimID: "s1-0", ClaimStatus: ClaimStatusVerified, Verdict: &VerifiedVerdict{Verdict: VerdictDisputed}},
		{Kind: LiveEventResult, ID: "s1", Segment: opening, ClaimID: "s1-1", ClaimStatus: ClaimStatusVerified, Verdict: &VerifiedVerdict{Verdict: VerdictCredible}},
		{Kind: LiveEventSpeakerTally, SpeakerTally: &SpeakerTally{Speaker: "A", Credible: 1, Disputed: 1}},
	}

	corrected := applyCorrections(events, []domain.ClaimCorrection{correctionOf(unemploymentClaim, VerdictCredible)})

	want := &SpeakerTally{Speaker: "A", Credible: 2}
	if diff := cmp.Diff(want, corrected[len(corrected)-1].SpeakerTally); diff != "" {
		t.Errorf("last tally mismatch (-want +got):\n%s", diff)
	}
}

func TestApplyCorrectionsReachesEveryOccurrenceOfTheClaim(t *testing.T) {
	t.Parallel()
	repeated := LiveEvent{
		Kind: LiveEventClaims, ID: "s9", Segment: domain.Segment{Speaker: "B"},
		Claims: []AtomicClaim{{ClaimID: "s9-0", Text: "le chômage a baissé de deux points."}},
	}
	corrected := applyCorrections(append(twoClaimEvents(), repeated), []domain.ClaimCorrection{correctionOf(unemploymentClaim, VerdictCredible)})

	var correctedClaimIDs []string
	for _, event := range corrected {
		if event.Source == SourceHuman {
			correctedClaimIDs = append(correctedClaimIDs, event.ClaimID)
		}
	}
	if diff := cmp.Diff([]string{"s1-0", "s9-0"}, correctedClaimIDs); diff != "" {
		t.Errorf("corrected claims mismatch (-want +got):\n%s", diff)
	}
}

func TestListCorrectionsTellsWhichOnesApply(t *testing.T) {
	t.Parallel()
	applied := correctionOf(unemploymentClaim, VerdictCredible)
	orphaned := correctionOf("Une phrase d'une analyse précédente.", VerdictDisputed)

	got := listCorrections(twoClaimEvents(), []domain.ClaimCorrection{applied, orphaned})

	want := []ListedCorrection{{ClaimCorrection: applied, Applied: true}, {ClaimCorrection: orphaned}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("list mismatch (-want +got):\n%s", diff)
	}
}

func TestFinalSpeakerTalliesCountsEachSpeakerWithAVerdict(t *testing.T) {
	t.Parallel()
	debtSpeech := domain.Segment{Speaker: "B"}
	events := append(twoClaimEvents(),
		LiveEvent{Kind: LiveEventClaims, ID: "s2", Segment: debtSpeech, Claims: []AtomicClaim{{ClaimID: "s2-0", Text: debtClaim}}},
		LiveEvent{Kind: LiveEventResult, ID: "s2", Segment: debtSpeech, ClaimID: "s2-0", ClaimStatus: ClaimStatusVerified, Verdict: &VerifiedVerdict{Verdict: VerdictUnverifiable}},
	)
	unattributed := []LiveEvent{
		{Kind: LiveEventClaims, ID: "s3", Claims: []AtomicClaim{{ClaimID: "s3-0", Text: debtClaim}}},
		{Kind: LiveEventResult, ID: "s3", ClaimID: "s3-0", ClaimStatus: ClaimStatusVerified, Verdict: &VerifiedVerdict{Verdict: VerdictCredible}},
	}
	events = append(events, unattributed...)
	uncheckedSpeech := domain.Segment{Speaker: "C"}
	events = append(events,
		LiveEvent{Kind: LiveEventClaims, ID: "s4", Segment: uncheckedSpeech, Claims: []AtomicClaim{{ClaimID: "s4-0", Text: debtClaim}}},
		LiveEvent{Kind: LiveEventResult, ID: "s4", Segment: uncheckedSpeech, ClaimID: "s4-0", ClaimStatus: ClaimStatusUnchecked},
	)
	want := []LiveEvent{
		{Kind: LiveEventSpeakerTally, SpeakerTally: &SpeakerTally{Speaker: "A", Disputed: 1, MisleadingFraming: 1}},
		{Kind: LiveEventSpeakerTally, SpeakerTally: &SpeakerTally{Speaker: "B", Unverifiable: 1}},
	}
	if diff := cmp.Diff(want, finalSpeakerTallies(events)); diff != "" {
		t.Errorf("tallies mismatch (-want +got):\n%s", diff)
	}
}
