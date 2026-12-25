package officialstats

import (
	"os"
	"testing"

	"github.com/verovec/truth-in-stream/backend/internal/claimtype"
	"github.com/verovec/truth-in-stream/backend/internal/llm"
)

// TestClassifierChoosesTheIndicatorLive asks a real model to choose among the indicators:
// only it can tell that their names and the classifier's instructions are understood. It runs
// when TEST_CLASSIFIER_LIVE_MODEL names a Claude model, with ANTHROPIC_API_KEY.
func TestClassifierChoosesTheIndicatorLive(t *testing.T) {
	model := os.Getenv("TEST_CLASSIFIER_LIVE_MODEL")
	if model == "" {
		t.Skip("set TEST_CLASSIFIER_LIVE_MODEL to ask a real model")
	}
	classifier, err := claimtype.New(claimtype.Config{
		Provider:   llm.ProviderAnthropic,
		APIKey:     os.Getenv("ANTHROPIC_API_KEY"),
		Model:      model,
		Indicators: Indicators(),
		Countries:  Countries(),
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		claim         string
		wantIndicator string
		wantCountry   string
	}{
		{"national rate", "Le chômage est à 7,5 % en 2023.", "taux de chômage", france},
		{"rounded figure", "Les Françaises ont fait 1,6 enfant chacune en 2024.", "indice de fécondité", france},
		{"comparison with a country", "L'Italie est plus endettée que nous par rapport à son PIB.", "dette publique en % du PIB", "Italie"},
		{"comparison of years", "Le déficit public est passé de 4,7 à 5,8 % du PIB entre 2022 et 2024.", "déficit public en % du PIB", france},
		{"part of the population", "Le taux d'emploi des seniors a dépassé 60 % en 2024.", "", ""},
		{"region", "En Île-de-France, le taux de chômage est de 7 %.", "", ""},
		{"month", "L'inflation était de 1,2 % en octobre 2024.", "", ""},
		{"amount in euros", "La dette publique atteint 3 300 milliards d'euros.", "", ""},
		{"rank", "La France a les prélèvements obligatoires les plus élevés d'Europe.", "", ""},
		{"country not offered", "Au Japon, le taux de chômage est de 2,5 % en 2024.", "", ""},
		{"related notion", "La dette des ménages dépasse 60 % du PIB.", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifier.Classify(t.Context(), tt.claim)
			if got.Indicator != tt.wantIndicator || (tt.wantIndicator != "" && got.Country != tt.wantCountry) {
				t.Errorf("%q: chose %q for %q, want %q for %q", tt.claim, got.Indicator, got.Country, tt.wantIndicator, tt.wantCountry)
			}
		})
	}
}
