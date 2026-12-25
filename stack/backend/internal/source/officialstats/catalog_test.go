package officialstats

import (
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/stats/eurostat"
)

// Any other empty dimension would mix several series into one passage.
func TestCatalogKeysLeaveOnlyTheCountryEmpty(t *testing.T) {
	t.Parallel()
	for name, indicator := range indicators {
		if !strings.HasSuffix(indicator.key, ".") || strings.Contains(indicator.key, "..") {
			t.Errorf("%s: key %q, want only its last dimension empty", name, indicator.key)
		}
	}
}

func TestEveryIndicatorHasItsOwnSeries(t *testing.T) {
	t.Parallel()
	named := map[string]string{}
	for name, indicator := range indicators {
		series := indicator.dataset + "/" + indicator.key
		if other, taken := named[series]; taken {
			t.Errorf("%q and %q both read %s", name, other, series)
		}
		named[series] = name
	}
}

// TestCatalogAnswersLive reads every indicator of the catalog from the real Eurostat: only it
// can tell that a key is wrong, or that a dataset was replaced and no longer grows.
func TestCatalogAnswersLive(t *testing.T) {
	if os.Getenv("TEST_EUROSTAT_LIVE") == "" {
		t.Skip("set TEST_EUROSTAT_LIVE to check the catalog against Eurostat")
	}
	pack := New(eurostat.New(eurostat.Config{HTTPClient: http.DefaultClient}), slog.New(slog.DiscardHandler))
	if err := pack.Refresh(t.Context()); err != nil {
		t.Error(err)
	}
	for name := range indicators {
		// The homicide rate has no figure for the EU as a whole.
		if countries := len(pack.byIndicator[name]); countries < len(countryNames)-1 {
			t.Errorf("%s: figures for %d countries, want almost all", name, countries)
		}
		// Some figures come out two years after the one they measure.
		recentYears := []string{yearsAgo(1), yearsAgo(2), yearsAgo(3)}
		if passage := pack.byIndicator[name][france].Passage; !slices.ContainsFunc(recentYears, func(year string) bool {
			return strings.Contains(passage, "\n"+year+" : ")
		}) {
			t.Errorf("%s: no recent figure for France in %s", name, passage)
		}
		for _, evidence := range pack.byIndicator[name] {
			if evidence.Source.Date == "" {
				t.Errorf("%s has no update date", evidence.ID)
			}
			t.Log(evidence.Passage)
		}
	}
}

func yearsAgo(years int) string { return strconv.Itoa(time.Now().Year() - years) }
