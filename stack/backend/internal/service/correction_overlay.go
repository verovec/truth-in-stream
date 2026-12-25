package service

import (
	"maps"
	"slices"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/source"
)

// ListedCorrection is a stored correction and whether it has an effect. Applied
// is false when no claim of the current analysis carries the corrected text,
// which happens when a re-analysis words the claim differently.
type ListedCorrection struct {
	domain.ClaimCorrection
	Applied bool
}

func listCorrections(events []LiveEvent, corrections []domain.ClaimCorrection) []ListedCorrection {
	analyzed := claimKeys(events)
	listed := make([]ListedCorrection, 0, len(corrections))
	for _, correction := range corrections {
		listed = append(listed, ListedCorrection{ClaimCorrection: correction, Applied: analyzed[correction.Key()]})
	}
	return listed
}

func claimKeys(events []LiveEvent) map[string]bool {
	keys := make(map[string]bool)
	for _, event := range events {
		for _, claim := range event.Claims {
			keys[domain.ClaimKey(claim.Text)] = true
		}
	}
	return keys
}

// applyCorrections returns the events of a stored analysis with its human
// corrections on top. Nothing is rewritten: each correction is appended as one
// more result for its claim, and a claim's last result is the one every reader
// keeps. The speaker tallies are appended again so they count the corrected
// verdicts. A correction whose claim is not in the analysis has no effect.
func applyCorrections(events []LiveEvent, corrections []domain.ClaimCorrection) []LiveEvent {
	results := correctionResults(events, corrections)
	if len(results) == 0 {
		return events
	}
	correctedEvents := slices.Concat(events, results)
	return append(correctedEvents, finalSpeakerTallies(correctedEvents)...)
}

// correctionResults corrects a claim stated twice in both places.
func correctionResults(events []LiveEvent, corrections []domain.ClaimCorrection) []LiveEvent {
	correctionByClaim := make(map[string]domain.ClaimCorrection, len(corrections))
	for _, correction := range corrections {
		correctionByClaim[correction.Key()] = correction
	}

	var results []LiveEvent
	for _, event := range events {
		for _, claim := range event.Claims {
			if correction, corrected := correctionByClaim[domain.ClaimKey(claim.Text)]; corrected {
				results = append(results, correctionResult(event, claim.ClaimID, correction))
			}
		}
	}
	return results
}

// correctionResult is the result event a human verdict stands for. announcement
// is the event that announced the claim: it locates it in the transcript. The
// result carries no score: a human gives none.
func correctionResult(announcement LiveEvent, claimID string, correction domain.ClaimCorrection) LiveEvent {
	return LiveEvent{
		Kind:        LiveEventResult,
		ID:          announcement.ID,
		Segment:     announcement.Segment,
		ClaimID:     claimID,
		ClaimStatus: ClaimStatusVerified,
		Source:      SourceHuman,
		Verdict: &VerifiedVerdict{
			Verdict:   correction.Verdict,
			Rationale: correction.Reason,
			Citations: correctionCitations(correction.SourceURL),
		},
	}
}

// correctionCitations cites the page a human relied on as a press article is cited:
// readers see its host as the source.
func correctionCitations(sourceURL string) []domain.SegmentMatch {
	if sourceURL == "" {
		return nil
	}
	host := webPageHost(sourceURL)
	return []domain.SegmentMatch{{
		Kind:       domain.MatchKindEvidence,
		EvidenceID: source.NewEvidenceID(source.KindAttribution, host, 0).String(),
		Sources:    []domain.Source{{Title: host, URL: sourceURL}},
	}}
}

// finalSpeakerTallies returns one tally event per speaker, counted from the final
// state of their claims.
func finalSpeakerTallies(events []LiveEvent) []LiveEvent {
	memory := newSpeakerMemory()
	tallyBySpeaker := make(map[string]SpeakerTally)
	for _, claim := range terminalClaims(events) {
		speaker, statement := claim.speaker, claim.statement
		if speaker == "" || statement.Verdict == "" {
			continue
		}
		tallyBySpeaker[speaker] = memory.observeVerdict(speaker, statement.Verdict, len(statement.Flags) > 0)
	}

	tallies := make([]LiveEvent, 0, len(tallyBySpeaker))
	for _, speaker := range slices.Sorted(maps.Keys(tallyBySpeaker)) {
		tally := tallyBySpeaker[speaker]
		tallies = append(tallies, LiveEvent{Kind: LiveEventSpeakerTally, SpeakerTally: &tally})
	}
	return tallies
}
