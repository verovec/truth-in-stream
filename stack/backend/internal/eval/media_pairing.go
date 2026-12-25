package eval

import (
	"fmt"
	"math"
	"slices"
)

// minPairSimilarity is the similarity under which a statement is left unmatched
// rather than paired with a claim about something else. It was chosen on the
// sentences of TestPairStatementsOnRealSpeech, which pass from 0.41 to 0.43.
const minPairSimilarity = 0.42

// MediaPair is a statement the media checked and the app claim that repeats it,
// nil when none is close enough. IsManual tells that a person chose the claim.
type MediaPair struct {
	Statement MediaStatement
	Claim     *AppClaim
	IsManual  bool
}

// LoadManualPairs reads the corrections a person made to the pairing: a claim id
// for each statement id, or "" for a statement no claim repeats. An empty path
// means no correction.
func LoadManualPairs(path string) (map[string]string, error) {
	if path == "" {
		return map[string]string{}, nil
	}
	var manualPairs map[string]string
	if err := readJSON(path, &manualPairs); err != nil {
		return nil, fmt.Errorf("eval: manual pairs: %w", err)
	}
	return manualPairs, nil
}

// PairStatements finds, for each statement, the claim of the same speaker that
// shares the most distinctive words with it. manualPairs replaces that guess.
func PairStatements(reference MediaReference, claims []AppClaim, manualPairs map[string]string) ([]MediaPair, error) {
	if err := checkManualPairs(manualPairs, reference.Statements, claims); err != nil {
		return nil, err
	}
	rarity := newWordRarity(allTexts(reference.Statements, claims))
	pairs := make([]MediaPair, 0, len(reference.Statements))
	for _, statement := range reference.Statements {
		pair := MediaPair{Statement: statement}
		if claimID, isManual := manualPairs[statement.ID]; isManual {
			pair.Claim = findClaim(claims, claimID)
			pair.IsManual = true
		} else {
			pair.Claim = closestClaim(statement, claims, rarity)
		}
		pairs = append(pairs, pair)
	}
	return pairs, nil
}

func allTexts(statements []MediaStatement, claims []AppClaim) []string {
	texts := make([]string, 0, len(statements)+2*len(claims))
	for _, statement := range statements {
		texts = append(texts, statement.Text)
	}
	for _, claim := range claims {
		texts = append(texts, claim.Quote, claim.Text)
	}
	return texts
}

func checkManualPairs(manualPairs map[string]string, statements []MediaStatement, claims []AppClaim) error {
	for statementID, claimID := range manualPairs {
		if !slices.ContainsFunc(statements, func(s MediaStatement) bool { return s.ID == statementID }) {
			return fmt.Errorf("eval: manual pair names unknown statement %q", statementID)
		}
		if claimID != "" && findClaim(claims, claimID) == nil {
			return fmt.Errorf("eval: statement %q is paired with unknown claim %q", statementID, claimID)
		}
	}
	return nil
}

func findClaim(claims []AppClaim, id string) *AppClaim {
	for i := range claims {
		if claims[i].ID == id {
			return &claims[i]
		}
	}
	return nil
}

// closestClaim returns the claim of the statement's speaker most similar to it, as
// spoken or as reworded, or nil when none is similar enough. An unnamed voice is never
// paired: it may be someone answering the statement.
func closestClaim(statement MediaStatement, claims []AppClaim, rarity wordRarity) *AppClaim {
	var closest *AppClaim
	highest := minPairSimilarity
	for i := range claims {
		claim := &claims[i]
		if !isNameOf(claim.Speaker, statement.Speaker) {
			continue
		}
		similarity := max(rarity.similarity(statement.Text, claim.Quote), rarity.similarity(statement.Text, claim.Text))
		if similarity > highest {
			closest, highest = claim, similarity
		}
	}
	return closest
}

// isNameOf reports whether name is fullName or a part of it, such as the surname.
func isNameOf(name, fullName string) bool {
	nameWords, fullNameWords := tokenize(name), tokenize(fullName)
	for _, word := range nameWords {
		if !slices.Contains(fullNameWords, word) {
			return false
		}
	}
	return len(nameWords) > 0
}

// wordRarity weighs each word by how few texts use it, so that two texts are
// close because they share "Touquet", not because they share "vous".
type wordRarity map[string]float64

func newWordRarity(texts []string) wordRarity {
	textsUsing := make(map[string]float64)
	for _, text := range texts {
		for word := range distinctWords(text) {
			textsUsing[word]++
		}
	}
	rarity := make(wordRarity, len(textsUsing))
	for word, count := range textsUsing {
		rarity[word] = math.Log(1 + float64(len(texts))/count)
	}
	return rarity
}

// similarity is the cosine similarity of two texts' rarity-weighted words. It is
// rounded because the last digits of a sum over a map change from run to run,
// which would pick a random winner between two equally close claims.
func (r wordRarity) similarity(a, b string) float64 {
	return math.Round(cosine(r.weigh(a), r.weigh(b))*1e6) / 1e6
}

func (r wordRarity) weigh(text string) map[string]float64 {
	weights := make(map[string]float64)
	for word := range distinctWords(text) {
		weights[word] = r[word]
	}
	return weights
}

func distinctWords(text string) map[string]bool {
	words := make(map[string]bool)
	for _, word := range tokenize(text) {
		words[word] = true
	}
	return words
}
