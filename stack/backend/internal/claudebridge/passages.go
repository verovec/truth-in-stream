package claudebridge

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxPassages    = 5
	longestPassage = 500
	// fewestSharedWords is what makes a paragraph about the statement.
	fewestSharedWords = 2
)

// commonWords say nothing about what a text is about. Written without accents.
var commonWords = strings.Fields(`
	ainsi alors apres aucun aussi autre autres avait avant avec avoir beaucoup bien cela celle celui ceux
	cette chaque comme contre dans depuis dire dont elle elles encore entre etaient etait etes etre fait faire
	faut ferait hier ici jamais jusqu leur leurs lors mais meme memes moins notre nous parce pendant peut
	peuvent plus plusieurs pour pourquoi quand quel quelle quelles quels quoi sans sera seront sont sous
	tous tout toute toutes tres trop votre vous
	about after also because been before between from have more most only other over since some than that
	their them then there these they this were what when which while will with would your`)

// wordPattern keeps a decimal number, such as 1,5, in one piece.
var wordPattern = regexp.MustCompile(`\d+(?:[.,]\d+)+|[\p{L}\d]+`)

// passagesAbout returns the paragraphs that share the most words with statement, in
// page order. Numbers alone do not make a paragraph about the statement.
func passagesAbout(statement string, paragraphs []string) []string {
	wanted := significantWords(statement)
	type candidate struct {
		position    int
		sharedWords int
	}
	var candidates []candidate
	seen := map[string]bool{}
	for position, paragraph := range paragraphs {
		if seen[paragraph] {
			continue
		}
		seen[paragraph] = true
		shared := sharedWords(wanted, significantWords(paragraph))
		if len(shared) >= fewestSharedWords && slices.ContainsFunc(shared, isNotNumber) {
			candidates = append(candidates, candidate{position, len(shared)})
		}
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return cmp.Compare(b.sharedWords, a.sharedWords) })
	closest := candidates[:min(len(candidates), maxPassages)]
	slices.SortFunc(closest, func(a, b candidate) int { return cmp.Compare(a.position, b.position) })

	passages := make([]string, len(closest))
	for i, chosen := range closest {
		passages[i] = shorten(paragraphs[chosen.position])
	}
	return passages
}

func sharedWords(wanted, words map[string]bool) []string {
	var shared []string
	for word := range wanted {
		if words[word] {
			shared = append(shared, word)
		}
	}
	return shared
}

// significantWords returns the numbers of text, its acronyms and its words of four
// letters or more, in lower case and without accents, common words left out.
func significantWords(text string) map[string]bool {
	words := map[string]bool{}
	for _, written := range wordPattern.FindAllString(withoutAccents(text), -1) {
		word := strings.ToLower(written)
		isLong := utf8.RuneCountInString(word) > 3
		if (isLong || isNumber(word) || isAcronym(written)) && !slices.Contains(commonWords, word) {
			words[word] = true
		}
	}
	return words
}

func isNumber(word string) bool { return unicode.IsDigit(rune(word[0])) }

func isNotNumber(word string) bool { return !isNumber(word) }

func isAcronym(written string) bool { return len(written) > 1 && written == strings.ToUpper(written) }

func withoutAccents(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(text))
}

func shorten(paragraph string) string {
	letters := []rune(paragraph)
	if len(letters) <= longestPassage {
		return paragraph
	}
	return string(letters[:longestPassage]) + "…"
}
