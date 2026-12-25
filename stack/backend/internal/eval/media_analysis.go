package eval

import (
	"errors"
	"fmt"
	"slices"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/verify"
)

// AppClaim is one claim the app detected in a video, with its final verdict and
// the evidence it cites. Quote is what the speaker said, empty when the app did not
// find it in the speech, and Text the app's own wording of it. Verdict is empty when
// the check failed or never ran, and Speaker is empty when the voice was not named.
type AppClaim struct {
	ID       string
	Speaker  string
	Quote    string
	Text     string
	Verdict  string
	Evidence []domain.SegmentMatch
}

func (c AppClaim) isDecided() bool {
	return c.Verdict == verify.VerdictCredible || c.Verdict == verify.VerdictDisputed
}

// hidesEvidence reports whether the evidence is missing: the app never decides
// without citing some.
func (c AppClaim) hidesEvidence() bool {
	return c.isDecided() && len(c.Evidence) == 0
}

// citedPages lists the pages behind the verdict, each once. A Wikipedia passage
// names its page as an article, any other evidence as sources.
func (c AppClaim) citedPages() []string {
	var pages []string
	for _, evidence := range c.Evidence {
		if evidence.Article != nil {
			pages = append(pages, evidence.Article.URL)
		}
		for _, source := range evidence.Sources {
			pages = append(pages, source.URL)
		}
	}
	slices.Sort(pages)
	return slices.DeleteFunc(slices.Compact(pages), func(page string) bool { return page == "" })
}

// mayRepeatMedia reports whether the app may repeat the media's answer rather
// than judge by itself: the verdict cites the curated corpus, which holds
// published fact-checks, or a page of the outlets' websites.
func (c AppClaim) mayRepeatMedia(outletDomains []string) bool {
	citesCorpus := slices.ContainsFunc(c.Evidence, func(evidence domain.SegmentMatch) bool {
		return evidence.Kind == domain.MatchKindClaim
	})
	citesOutlet := slices.ContainsFunc(c.citedPages(), func(page string) bool {
		return slices.Contains(outletDomains, registeredDomain(page))
	})
	return citesCorpus || citesOutlet
}

// analysisResponse is the part of GET /api/videos/{id}/analysis read here.
type analysisResponse struct {
	Status   domain.VideoAnalysisStatus `json:"analysis_status"`
	Frames   []analysisFrame            `json:"frames"`
	Speakers []struct {
		Label string `json:"label"`
		Name  string `json:"name"`
	} `json:"speakers"`
}

// analysisFrame is one frame of the analysis. Type tells which fields it fills.
type analysisFrame struct {
	Type string `json:"type"`

	// "subtitle": a sentence and the label of the voice that says it.
	ID      string `json:"id"`
	Speaker string `json:"speaker"`

	// "claims": the claims found in a group of subtitles.
	SegmentIDs []string `json:"segment_ids"`
	Claims     []struct {
		ClaimID string `json:"claim_id"`
		Quote   string `json:"quote"`
		Text    string `json:"text"`
	} `json:"claims"`

	// "claim_result": a step or the end of a claim's check.
	ClaimID string                `json:"claim_id"`
	Verdict string                `json:"verdict"`
	Matches []domain.SegmentMatch `json:"matches"`
}

// LoadAppClaims reads the claims of a completed analysis, saved as served by
// GET /api/videos/{id}/analysis to an admin while DEBUG_FACT_CHECK is on. Any
// other response hides the evidence, without which a verdict borrowed from a
// published fact-check would pass for the app's own.
func LoadAppClaims(path string) ([]AppClaim, error) {
	var response analysisResponse
	if err := readJSON(path, &response); err != nil {
		return nil, fmt.Errorf("eval: video analysis: %w", err)
	}
	if response.Status != domain.VideoAnalysisComplete {
		return nil, fmt.Errorf("eval: the video analysis has status %q, want %q", response.Status, domain.VideoAnalysisComplete)
	}
	claims := response.claims()
	if len(claims) == 0 {
		return nil, errors.New("eval: the video analysis holds no claim")
	}
	if slices.ContainsFunc(claims, AppClaim.hidesEvidence) {
		return nil, errors.New("eval: the video analysis hides the evidence of its verdicts: was it read by an admin with DEBUG_FACT_CHECK on?")
	}
	return claims, nil
}

func (r analysisResponse) claims() []AppClaim {
	speakers := r.speakerBySubtitle()
	results := r.finalResults()
	var claims []AppClaim
	for _, frame := range r.Frames {
		for _, announced := range frame.Claims {
			result := results[announced.ClaimID]
			claims = append(claims, AppClaim{
				ID:       announced.ClaimID,
				Speaker:  firstNamedSpeaker(frame.SegmentIDs, speakers),
				Quote:    announced.Quote,
				Text:     announced.Text,
				Verdict:  result.Verdict,
				Evidence: result.Matches,
			})
		}
	}
	return claims
}

// firstNamedSpeaker names the person speaking in a group of subtitles. A group has
// one voice, but the transcriber may leave its first subtitles without a label.
func firstNamedSpeaker(subtitleIDs []string, speakers map[string]string) string {
	for _, id := range subtitleIDs {
		if speakers[id] != "" {
			return speakers[id]
		}
	}
	return ""
}

func (r analysisResponse) speakerBySubtitle() map[string]string {
	nameByLabel := make(map[string]string, len(r.Speakers))
	for _, speaker := range r.Speakers {
		nameByLabel[speaker.Label] = speaker.Name
	}
	names := make(map[string]string)
	for _, frame := range r.Frames {
		if frame.Type == "subtitle" {
			names[frame.ID] = nameByLabel[frame.Speaker]
		}
	}
	return names
}

// finalResults keeps the last verdict the app gave each claim. A later result
// without a verdict does not erase an earlier one, which is how the recap counts
// too.
func (r analysisResponse) finalResults() map[string]analysisFrame {
	results := make(map[string]analysisFrame)
	for _, frame := range r.Frames {
		if frame.Type == "claim_result" && frame.Verdict != "" {
			results[frame.ClaimID] = frame
		}
	}
	return results
}
