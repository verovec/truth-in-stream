package claudebridge

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPassagesAboutKeepsTheClosestParagraphsInPageOrder(t *testing.T) {
	const (
		unrelated = "La météo sera clémente sur la moitié nord du pays."
		close1    = "Les OBLIGATIONS de quitter le territoire sont rarement exécutées."
		closest   = "En 2022, 10 % des obligations de quitter le territoire ont été executees."
		oneWord   = "Le territoire compte plus de trente mille communes."
	)
	got := passagesAbout(statement, []string{unrelated, close1, closest, close1, oneWord})
	if want := []string{close1, closest}; !slices.Equal(got, want) {
		t.Errorf("passages = %q, want %q", got, want)
	}
}

func TestPassagesAboutIgnoresAccents(t *testing.T) {
	paragraphs := []string{"Le chomage a baisse, dit le president."}
	if got := passagesAbout("Le chômage a baissé en 2022.", paragraphs); len(got) != 1 {
		t.Errorf("passages = %q, want the paragraph written without accents", got)
	}
}

func TestPassagesAboutIgnoresCommonWords(t *testing.T) {
	const jobs = "Le chômage a baissé dans toutes les régions pour les jeunes depuis 2017."
	cookies := "Nous utilisons des cookies dans toutes nos pages pour mesurer leur audience depuis cette adresse."
	if got := passagesAbout(jobs, []string{cookies}); len(got) != 0 {
		t.Errorf("passages = %q, want none", got)
	}
}

func TestPassagesAboutReadsNumbersAndAcronyms(t *testing.T) {
	const growth = "Le PIB a crû de 1,5 % en 2023."
	tests := []struct {
		name      string
		statement string
		paragraph string
		wantKept  bool
	}{
		{"an acronym and a year", growth, "Le PIB français a progressé de 0,9 % en 2023.", true},
		{"an acronym and a decimal", growth, "Hausse du PIB : 1,5 % sur un an.", true},
		{"a single digit", "Le chômage est à 7 %.", "Le chômage atteint 7 % ce trimestre.", true},
		{"numbers alone", growth, "En 2023, la hausse a été de 1,5 % selon la direction.", false},
		{"the digits of a decimal in dates", growth, "Le PIB, publié le 1 mars, a été corrigé le 5 mars.", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if kept := len(passagesAbout(tt.statement, []string{tt.paragraph})) == 1; kept != tt.wantKept {
				t.Errorf("%q kept = %t, want %t", tt.paragraph, kept, tt.wantKept)
			}
		})
	}
}

func TestPassagesAboutLimitsNumberAndLength(t *testing.T) {
	long := strings.Repeat("é", longestPassage)
	const furthest = "Le territoire et les obligations."
	paragraphs := append(make([]string, 0, 1+maxPassages), furthest)
	for i := range maxPassages {
		paragraphs = append(paragraphs, fmt.Sprintf("Quitter le territoire, obligations, page %d %s", i, long))
	}

	got := passagesAbout(statement, paragraphs)
	if len(got) != maxPassages || slices.Contains(got, furthest) {
		t.Fatalf("got %d passages, want the %d closest", len(got), maxPassages)
	}
	if length := utf8.RuneCountInString(got[0]); length != longestPassage+1 || !strings.HasSuffix(got[0], "…") {
		t.Errorf("a passage has %d letters, want %d and the sign that it goes on", length, longestPassage)
	}
}
