package eval

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

// mediaOutcome is what the app did with one statement the media checked, worded
// as the report prints it.
type mediaOutcome string

const (
	outcomeUnsettled     mediaOutcome = "not settled by the media, left out"
	outcomeNoClaim       mediaOutcome = "without a matching claim"
	outcomeUndecided     mediaOutcome = "matched, left undecided"
	outcomeTrueCredible  mediaOutcome = "true, shown as credible"
	outcomeFalseDisputed mediaOutcome = "false, shown as disputed"
	outcomeTrueDisputed  mediaOutcome = "true, shown as disputed"
	outcomeFalseCredible mediaOutcome = "false, shown as credible"
)

// mediaOutcomes lists the outcomes in the order the report prints them.
var mediaOutcomes = []mediaOutcome{
	outcomeUnsettled,
	outcomeNoClaim,
	outcomeUndecided,
	outcomeTrueCredible,
	outcomeFalseDisputed,
	outcomeTrueDisputed,
	outcomeFalseCredible,
}

func (p MediaPair) outcome() mediaOutcome {
	expected := p.Statement.expectedVerdict()
	if expected == mediaUnsettled {
		return outcomeUnsettled
	}
	if p.Claim == nil {
		return outcomeNoClaim
	}
	if !p.Claim.isDecided() {
		return outcomeUndecided
	}
	isTrue := expected == verify.VerdictCredible
	isShownCredible := p.Claim.Verdict == verify.VerdictCredible
	switch {
	case isTrue && isShownCredible:
		return outcomeTrueCredible
	case isTrue:
		return outcomeTrueDisputed
	case isShownCredible:
		return outcomeFalseCredible
	default:
		return outcomeFalseDisputed
	}
}

// FormatMediaReport renders the comparison: the figures first, then what a
// person needs to check the pairing they rest on.
func FormatMediaReport(reference MediaReference, pairs []MediaPair, claims []AppClaim) string {
	report := mediaReport{
		pairs:         pairs,
		claims:        claims,
		outletDomains: reference.outletDomains(),
		pairsPerClaim: countPairsPerClaim(pairs),
	}
	report.printf("%s (%s)\n", reference.Debate, reference.Date)
	report.writeMissingSpeakers()
	report.writeFigures()
	report.writePairs()
	report.writeUnpairedClaims()
	return report.text.String()
}

type mediaReport struct {
	text          strings.Builder
	pairs         []MediaPair
	claims        []AppClaim
	outletDomains []string
	pairsPerClaim map[string]int
}

func (r *mediaReport) printf(format string, values ...any) {
	fmt.Fprintf(&r.text, format, values...)
}

// writeMissingSpeakers names the people no claim is attributed to, often because
// the app gives their voice another name.
func (r *mediaReport) writeMissingSpeakers() {
	var missing []string
	for _, pair := range r.pairs {
		speaker := pair.Statement.Speaker
		isNamed := slices.ContainsFunc(r.claims, func(claim AppClaim) bool { return isNameOf(claim.Speaker, speaker) })
		if !isNamed && !slices.Contains(missing, speaker) {
			missing = append(missing, speaker)
		}
	}
	for _, speaker := range missing {
		r.printf("\nWARNING: no claim comes from a voice named %q: this speaker's statements can only be paired by hand.\n", speaker)
	}
}

func (r *mediaReport) writeFigures() {
	counts := countOutcomes(r.pairs)
	r.printf("\n%d statements checked by the media:\n", len(r.pairs))
	for _, outcome := range mediaOutcomes {
		r.printf("  %3d %s\n", counts[outcome], outcome)
	}
	independent := slices.DeleteFunc(slices.Clone(r.pairs), r.pairMayRepeatMedia)
	r.printf("\nSame verdict as the media, when the app decides (check the pairs below first):\n")
	r.printf("  all verdicts: %s\n", agreement(counts))
	r.printf("  not citing the curated corpus or these outlets: %s\n", agreement(countOutcomes(independent)))
}

func (r *mediaReport) pairMayRepeatMedia(pair MediaPair) bool {
	return pair.Claim != nil && pair.Claim.mayRepeatMedia(r.outletDomains)
}

func (r *mediaReport) writePairs() {
	r.printf("\nPairs to check by eye, a claim may be about another figure or year, or say the opposite:\n")
	for _, pair := range r.pairs {
		r.writeStatement(pair)
		if pair.Claim != nil {
			r.writePairedClaim(pair)
		}
	}
}

func (r *mediaReport) writeStatement(pair MediaPair) {
	r.printf("\n[%s] %s\n", pair.Statement.ID, pair.outcome())
	r.printf("  %s: %s\n", pair.Statement.Speaker, pair.Statement.Text)
	for _, check := range pair.Statement.Checks {
		r.printf("  %s: %s\n", check.Outlet, check.Rating)
	}
	if pair.IsManual {
		r.printf("  pairing set by hand\n")
	}
}

func (r *mediaReport) writePairedClaim(pair MediaPair) {
	r.printf("  app: %s\n", describeClaim(*pair.Claim))
	for _, page := range pair.Claim.citedPages() {
		r.printf("  cites: %s\n", page)
	}
	if r.pairMayRepeatMedia(pair) {
		r.printf("  cites the curated corpus or one of these outlets\n")
	}
	if r.pairsPerClaim[pair.Claim.ID] > 1 {
		r.printf("  this claim is paired with several statements: check that it fits each\n")
	}
}

func (r *mediaReport) writeUnpairedClaims() {
	r.printf("\nClaims paired with no statement, among them those of a voice unnamed or named differently:\n")
	for _, claim := range r.claims {
		if r.pairsPerClaim[claim.ID] == 0 {
			r.printf("  %s\n", describeClaim(claim))
		}
	}
}

func countOutcomes(pairs []MediaPair) map[mediaOutcome]int {
	counts := make(map[mediaOutcome]int)
	for _, pair := range pairs {
		counts[pair.outcome()]++
	}
	return counts
}

// agreement words how often the app agrees with the media, next to what a
// program calling every statement credible would get.
func agreement(counts map[mediaOutcome]int) string {
	same := counts[outcomeTrueCredible] + counts[outcomeFalseDisputed]
	decided := same + counts[outcomeTrueDisputed] + counts[outcomeFalseCredible]
	if decided == 0 {
		return "nothing to compare"
	}
	alwaysCredible := counts[outcomeTrueCredible] + counts[outcomeTrueDisputed]
	return fmt.Sprintf("%d of %d (%s); always answering credible: %d of %d",
		same, decided, pct(float64(same)/float64(decided)), alwaysCredible, decided)
}

func countPairsPerClaim(pairs []MediaPair) map[string]int {
	counts := make(map[string]int)
	for _, pair := range pairs {
		if pair.Claim != nil {
			counts[pair.Claim.ID]++
		}
	}
	return counts
}

// describeClaim starts with the claim id, which a manual pair needs, and gives both
// texts that pairing reads.
func describeClaim(claim AppClaim) string {
	speaker := cmp.Or(claim.Speaker, "unnamed voice")
	verdict := cmp.Or(claim.Verdict, "no verdict")
	spoken := ""
	if claim.Quote != "" {
		spoken = fmt.Sprintf("; said: %q", claim.Quote)
	}
	return fmt.Sprintf("[%s] %s: %s (%s)%s", claim.ID, speaker, claim.Text, verdict, spoken)
}
