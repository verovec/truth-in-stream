package sdmx

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

// TestCuratedSpecsAreWellFormed proves every curated series carries the fields the
// query and the rendered passage need, and that each spec's default period parses
// to a valid chunk index, so a run never publishes a datapoint the store rejects.
func TestCuratedSpecsAreWellFormed(t *testing.T) {
	groups := map[string][]Spec{
		"eurostat": EurostatSpecs(Window{}),
		"ecb":      ECBSpecs(Window{}),
		"oecd":     OECDSpecs(Window{}),
	}
	for name, specs := range groups {
		if len(specs) == 0 {
			t.Errorf("%s has no curated specs", name)
		}
		for _, s := range specs {
			if s.FlowRef == "" || s.Key == "" || s.Title == "" || s.Unit == "" || s.StartPeriod == "" {
				t.Errorf("%s spec %q is missing a required field: %+v", name, s.Title, s)
			}
			if strings.Contains(s.Key, "..") {
				t.Errorf("%s spec %q leaves a dimension of its key %q open", name, s.Title, s.Key)
			}
			// The default start period must be a period the store can key on.
			dp := domain.Datapoint{
				SourceName: "x", SourceURL: "https://x", Dataset: s.FlowRef,
				SeriesKey: s.Key, Title: s.Title, Unit: s.Unit, Period: s.StartPeriod,
			}
			if _, err := dp.PeriodChunkIndex(); err != nil {
				t.Errorf("%s spec %q default start %q is not a valid period: %v", name, s.Title, s.StartPeriod, err)
			}
		}
	}
}

func TestWindowOverridesSpecPeriodsWithoutMutating(t *testing.T) {
	base := ECBSpecs(Window{})
	baseStart := base[0].StartPeriod

	got := ECBSpecs(Window{Start: "2000-01", End: "2020-12"})
	if got[0].StartPeriod != "2000-01" || got[0].EndPeriod != "2020-12" {
		t.Errorf("window not applied: %+v", got[0])
	}
	// The package-level curated slice must be untouched by a windowed call.
	if ECBSpecs(Window{})[0].StartPeriod != baseStart {
		t.Errorf("windowed call mutated the shared curated specs")
	}
}

func TestEndpointsAreAnonymousSDMXCSV(t *testing.T) {
	for _, ep := range []Endpoint{EurostatEndpoint(), ECBEndpoint(), OECDEndpoint()} {
		if ep.ClientID != "" || ep.ClientIDHeader != "" {
			t.Errorf("endpoint %q is not anonymous", ep.SourceName)
		}
		if ep.BaseURL == "" || ep.SourceName == "" {
			t.Errorf("endpoint missing base url or source name: %+v", ep)
		}
	}
}

// TestCuratedSpecsAnswerLive reads every curated series from the real APIs: only they
// can tell that a key is refused or that a dataset stopped being updated.
func TestCuratedSpecsAnswerLive(t *testing.T) {
	if os.Getenv("TEST_SDMX_LIVE") == "" {
		t.Skip("set TEST_SDMX_LIVE to check the curated series against the real APIs")
	}
	catalogs := []struct {
		endpoint Endpoint
		specs    []Spec
	}{
		{ECBEndpoint(), ECBSpecs(Window{})},
		{EurostatEndpoint(), EurostatSpecs(Window{})},
		{OECDEndpoint(), OECDSpecs(Window{})},
	}
	for _, catalog := range catalogs {
		client := New(catalog.endpoint)
		for _, spec := range catalog.specs {
			figures, err := client.Fetch(t.Context(), spec)
			if err != nil {
				t.Errorf("%s: %v", spec.Dataset, err)
				continue
			}
			oldest := oldestRecentPeriod(spec)
			if !slices.ContainsFunc(figures, func(figure domain.Datapoint) bool { return figure.Period >= oldest }) {
				t.Errorf("%s: no figure since %s among %d", spec.Dataset, oldest, len(figures))
			}
		}
	}
}

// oldestRecentPeriod allows for the publication delay of a series that is still
// updated: six months for a monthly one, two years for a yearly one.
func oldestRecentPeriod(spec Spec) string {
	if strings.HasPrefix(spec.Key, "M.") || strings.HasSuffix(spec.Key, ".M") {
		return time.Now().AddDate(0, -6, 0).Format("2006-01")
	}
	return time.Now().AddDate(-2, 0, 0).Format("2006")
}
