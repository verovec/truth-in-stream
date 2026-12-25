package eval

import (
	"path/filepath"
	"testing"
)

// spokenSentence is a sentence of the debate as spoken, and the statement it
// voices, empty when the media did not check it.
type spokenSentence struct {
	StatementID string `json:"statement_id"`
	Speaker     string `json:"speaker"`
	Text        string `json:"text"`
	// AppClaims are what the app makes of the sentence. A claim can say something
	// else than the statement the sentence voices.
	AppClaims []struct {
		StatementID string `json:"statement_id"`
		Text        string `json:"text"`
		Quote       string `json:"quote"`
	} `json:"app_claims"`
}

func loadSpokenSentences(t *testing.T) []spokenSentence {
	t.Helper()
	var transcript struct {
		Sentences []spokenSentence `json:"sentences"`
	}
	if err := readJSON(filepath.Join("testdata", "media", "presidentielle-2022-spoken.json"), &transcript); err != nil {
		t.Fatal(err)
	}
	return transcript.Sentences
}

// TestPairStatementsOnRealSpeech pairs sentences of the debate's official
// transcript, then the claims the app drew from them, with the statements the
// media checked. It guards minPairSimilarity: nothing may be paired with the
// wrong statement, and most of what was checked must be found.
func TestPairStatementsOnRealSpeech(t *testing.T) {
	t.Parallel()
	sentences := loadSpokenSentences(t)
	spoken := make([]AppClaim, 0, len(sentences))
	var reworded []AppClaim
	for _, sentence := range sentences {
		spoken = append(spoken, AppClaim{ID: sentence.StatementID, Speaker: sentence.Speaker, Quote: sentence.Text})
		for _, claim := range sentence.AppClaims {
			reworded = append(reworded, AppClaim{ID: claim.StatementID, Speaker: sentence.Speaker, Text: claim.Text, Quote: claim.Quote})
		}
	}
	for name, tt := range map[string]struct {
		claims   []AppClaim
		minFound int
	}{
		"as spoken":           {spoken, 18},
		"as the app words it": {reworded, 7},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pairs, err := PairStatements(loadDebate2022(t), tt.claims, nil)
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, pair := range pairs {
				if pair.Claim == nil {
					continue
				}
				if pair.Claim.ID != pair.Statement.ID {
					t.Errorf("statement %q paired with %q", pair.Statement.ID, pair.Claim.Quote)
				}
				found++
			}
			if found < tt.minFound {
				t.Errorf("found %d checked statements, want at least %d", found, tt.minFound)
			}
		})
	}
}

func TestPairStatementsReadsQuoteAndText(t *testing.T) {
	t.Parallel()
	reference := MediaReference{Statements: []MediaStatement{ratedStatement("taxe", "la taxe carbone", "faux")}}
	for name, claim := range map[string]AppClaim{
		"as spoken":  {Speaker: lePen, Quote: "la taxe carbone", Text: "cet impôt écologique"},
		"as written": {Speaker: lePen, Text: "la taxe carbone"},
	} {
		pairs, err := PairStatements(reference, []AppClaim{claim}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if pairs[0].Claim == nil {
			t.Errorf("%s: the claim is not paired", name)
		}
	}
}

func TestPairStatementsWeighsTheWordsOfTheText(t *testing.T) {
	t.Parallel()
	reference := MediaReference{Statements: []MediaStatement{ratedStatement("taxe", "la taxe carbone", "faux")}}
	other := AppClaim{Speaker: lePen, Text: "la taxe foncière finance les hôpitaux publics bretons depuis janvier"}

	pairs, err := PairStatements(reference, []AppClaim{other}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pairs[0].Claim != nil {
		t.Error("a claim about another tax is paired with the statement")
	}
}

func TestPairStatementsRespectsSpeaker(t *testing.T) {
	t.Parallel()
	reference := MediaReference{Statements: []MediaStatement{ratedStatement("taxe", "la taxe carbone", "faux")}}
	for speaker, wantPaired := range map[string]bool{lePen: true, "Le Pen": true, "": false, macron: false, "Marin": false, "???": false} {
		claims := []AppClaim{{ID: "tax", Speaker: speaker, Text: "la taxe carbone"}}
		pairs, err := PairStatements(reference, claims, nil)
		if err != nil {
			t.Fatal(err)
		}
		if paired := pairs[0].Claim != nil; paired != wantPaired {
			t.Errorf("speaker %q: paired = %t, want %t", speaker, paired, wantPaired)
		}
	}
}

// TestPairStatementsPrefersFirstOfEqualClaims repeats the pairing because the
// rounding errors that could tell equal claims apart vary between runs.
func TestPairStatementsPrefersFirstOfEqualClaims(t *testing.T) {
	t.Parallel()
	reference := loadDebate2022(t)
	claims := make([]AppClaim, 0, 2*len(reference.Statements))
	for _, suffix := range []string{" first", " second"} {
		for _, statement := range reference.Statements {
			claims = append(claims, AppClaim{ID: statement.ID + suffix, Speaker: statement.Speaker, Text: statement.Text + " selon le candidat"})
		}
	}
	for range 20 {
		pairs, err := PairStatements(reference, claims, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range pairs {
			if want := pair.Statement.ID + " first"; pair.Claim.ID != want {
				t.Fatalf("claim = %q, want %q", pair.Claim.ID, want)
			}
		}
	}
}

func TestPairStatementsManualPairs(t *testing.T) {
	t.Parallel()
	reference := MediaReference{Statements: []MediaStatement{ratedStatement("taxe", "la taxe carbone", "faux")}}
	claims := []AppClaim{{ID: "same-words", Speaker: lePen, Text: "la taxe carbone"}, {ID: "other-words", Speaker: lePen, Text: "cet impôt écologique"}}
	for claimID, wantClaim := range map[string]*AppClaim{"other-words": &claims[1], "": nil} {
		pairs, err := PairStatements(reference, claims, map[string]string{"taxe": claimID})
		if err != nil {
			t.Fatal(err)
		}
		if pairs[0].Claim != wantClaim {
			t.Errorf("manual pair %q: claim = %+v, want %+v", claimID, pairs[0].Claim, wantClaim)
		}
	}
}

func TestPairStatementsRejectsUnknownManualPairs(t *testing.T) {
	t.Parallel()
	reference := MediaReference{Statements: []MediaStatement{ratedStatement("taxe", "la taxe carbone", "faux")}}
	claims := []AppClaim{{ID: "tax", Speaker: lePen, Text: "la taxe carbone"}}
	_, err := PairStatements(reference, claims, map[string]string{"taxe": "missing"})
	assertErrorSays(t, err, `unknown claim "missing"`)
	_, err = PairStatements(reference, claims, map[string]string{"missing": "tax"})
	assertErrorSays(t, err, `unknown statement "missing"`)
}
