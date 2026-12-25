package officialstats

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/verovec/truth-in-stream/backend/internal/source"
	"github.com/verovec/truth-in-stream/backend/internal/stats/eurostat"
)

// fakeEurostat answers each request with a CSV body, or with an error when it is empty. It
// opens no network connection, so that synctest can move the clock.
type fakeEurostat func(*http.Request) string

func (answer fakeEurostat) RoundTrip(request *http.Request) (*http.Response, error) {
	body := answer(request)
	if body == "" {
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func newPack(upstream fakeEurostat) *Pack {
	client := eurostat.New(eurostat.Config{HTTPClient: &http.Client{Transport: upstream}})
	return New(client, slog.New(slog.DiscardHandler))
}

// newFilledPack returns a pack whose indicators all have the figures of the fixture.
func newFilledPack(t *testing.T) *Pack {
	t.Helper()
	figures, err := os.ReadFile("testdata/eurostat_series.csv")
	if err != nil {
		t.Fatal(err)
	}
	pack := newPack(func(*http.Request) string { return string(figures) })
	if err := pack.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return pack
}

func ask(indicator, country string) source.Query {
	return source.Query{Hints: map[string]string{source.HintIndicator: indicator, source.HintCountry: country}}
}

func TestRetrieveReturnsAPassagePerCountry(t *testing.T) {
	t.Parallel()
	got, err := newFilledPack(t).Retrieve(t.Context(), ask("taux de chômage", "Allemagne"))
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}

	unemployment := source.Source{
		Name: "Eurostat",
		URL:  "https://ec.europa.eu/eurostat/databrowser/view/une_rt_a/default/table?lang=fr",
		Date: "2026-06-11",
	}
	want := []source.Evidence{
		{
			ID: source.EvidenceID{Kind: source.KindStatsEurostat, SourceID: "une_rt_a/A.Y15-74.PC_ACT.T.FR"},
			Passage: `taux de chômage : France
Moyenne annuelle, en % de la population active de 15 à 74 ans.
Dernière année publiée : 2023. Ces chiffres ne disent rien des mois suivants. Une année absente n'a pas de chiffre dans cette série d'Eurostat.
2022 : 7,3
2023 : 7,4 (rupture de série : comparer avec prudence aux années précédentes)`,
			Source: unemployment,
		},
		{
			ID: source.EvidenceID{Kind: source.KindStatsEurostat, SourceID: "une_rt_a/A.Y15-74.PC_ACT.T.DE"},
			Passage: `taux de chômage : Allemagne
Moyenne annuelle, en % de la population active de 15 à 74 ans.
Dernière année publiée : 2022. Ces chiffres ne disent rien des mois suivants. Une année absente n'a pas de chiffre dans cette série d'Eurostat.
2022 : 3,1`,
			Source: unemployment,
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("evidence mismatch (-want +got):\n%s", diff)
	}
}

func TestRetrieveReturnsNothingWithoutAMatchingFigure(t *testing.T) {
	t.Parallel()
	pack := newFilledPack(t)
	for name, query := range map[string]source.Query{
		"no hint":                  {Text: "une affirmation"},
		"unknown indicator":        ask("taux de chômage en Bretagne", "France"),
		"country without a figure": ask("taux de chômage", "Italie"),
		"country not in the list":  ask("taux de chômage", "Suisse"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if evidence, err := pack.Retrieve(t.Context(), query); err != nil || len(evidence) != 0 {
				t.Errorf("Retrieve = %+v, %v, want nothing", evidence, err)
			}
		})
	}
}

func TestRetrieveAnswersEveryIndicatorOffered(t *testing.T) {
	t.Parallel()
	pack := newFilledPack(t)
	if !slices.Contains(Countries(), "France") {
		t.Errorf("Countries() = %q, want France among them", Countries())
	}
	for _, indicator := range Indicators() {
		evidence, err := pack.Retrieve(t.Context(), ask(indicator, "France"))
		if err != nil || len(evidence) != 1 || !strings.HasPrefix(evidence[0].Passage, indicator+" : France\n") {
			t.Errorf("%s: Retrieve = %+v, %v, want the figures of France alone", indicator, evidence, err)
		}
	}
}

func figureOfFrance(figure string) string {
	return "TIME_PERIOD,OBS_VALUE,geo\n2023," + figure + ",FR\n"
}

func TestRefreshAsksForTheYearsOfEveryIndicator(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { // its clock starts in 2000
		var requested []string
		pack := newPack(func(request *http.Request) string {
			requested = append(requested, request.URL.String())
			return figureOfFrance("7.4")
		})
		if err := pack.Refresh(t.Context()); err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		if len(requested) != len(indicators) {
			t.Errorf("got %d requests, want one for each of the %d indicators", len(requested), len(indicators))
		}
		unemployment := "https://ec.europa.eu/eurostat/api/dissemination/sdmx/2.1/data/une_rt_a/A.Y15-74.PC_ACT.T." +
			"?endPeriod=2000&format=SDMX-CSV&startPeriod=1996"
		if !slices.Contains(requested, unemployment) {
			t.Errorf("requested %q, want %q among them", requested, unemployment)
		}
	})
}

func TestRefreshKeepsTheOtherIndicatorsWhenOneFails(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]string{
		"not found":      "",
		"without France": "TIME_PERIOD,OBS_VALUE,geo\n2023,3.1,DE\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pack := newPack(func(request *http.Request) string {
				if strings.Contains(request.URL.Path, "/ilc_li02/") {
					return answer
				}
				return figureOfFrance("7.4")
			})

			err := pack.Refresh(t.Context())

			if err == nil || !strings.Contains(err.Error(), "taux de pauvreté") {
				t.Errorf("Refresh = %v, want an error naming the failed indicator", err)
			}
			if got := len(pack.byIndicator); got != len(indicators)-1 {
				t.Errorf("got figures for %d indicators, want all but one of %d", got, len(indicators))
			}
		})
	}
}

// lastFigure returns the last line of the passage about France, or nothing without one.
func lastFigure(t *testing.T, pack *Pack) string {
	t.Helper()
	synctest.Wait()
	evidence, err := pack.Retrieve(t.Context(), ask("taux de chômage", "France"))
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if len(evidence) == 0 {
		return ""
	}
	lines := strings.Split(evidence[0].Passage, "\n")
	return lines[len(lines)-1]
}

func TestRefreshGivesUpOnAHangingIndicator(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pack := newPack(func(request *http.Request) string {
			if strings.Contains(request.URL.Path, "/ilc_li02/") {
				<-request.Context().Done()
				return ""
			}
			return figureOfFrance("7.4")
		})
		start := time.Now()

		if err := pack.Refresh(t.Context()); err == nil {
			t.Error("Refresh succeeded, want an error for the indicator that hangs")
		}
		if waited := time.Since(start); waited != indicatorTimeout {
			t.Errorf("waited %s, want %s", waited, indicatorTimeout)
		}
		if got := len(pack.byIndicator); got != len(indicators)-1 {
			t.Errorf("got figures for %d indicators, want all but one of %d", got, len(indicators))
		}
	})
}

func TestRetrieveWhileRefreshing(t *testing.T) {
	t.Parallel()
	pack := newFilledPack(t)
	var refreshed sync.WaitGroup
	refreshed.Go(func() {
		if err := pack.Refresh(t.Context()); err != nil {
			t.Errorf("Refresh: %v", err)
		}
	})
	for range 100 { // the race detector reports a missing lock
		if evidence, err := pack.Retrieve(t.Context(), ask("taux de chômage", "France")); err != nil || len(evidence) != 1 {
			t.Errorf("Retrieve = %+v, %v, want the figures of France", evidence, err)
		}
	}
	refreshed.Wait()
}

func TestKeepUpToDate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var answer atomic.Value
		answer.Store("")
		pack := newPack(func(*http.Request) string { return answer.Load().(string) })
		var logs bytes.Buffer
		pack.logger = slog.New(slog.NewTextHandler(&logs, nil))
		go pack.KeepUpToDate(t.Context())
		if got := lastFigure(t, pack); got != "" {
			t.Errorf("Eurostat down at startup: %q, want nothing", got)
		}
		if !strings.Contains(logs.String(), "taux de chômage") {
			t.Errorf("logs = %q, want a warning naming the indicators that failed", logs.String())
		}

		for _, step := range []struct {
			name, answer, want string
			after              time.Duration
		}{
			{"Eurostat back", figureOfFrance("7.4"), "2023 : 7,4", firstRetry},
			{"new figure", figureOfFrance("7.5"), "2023 : 7,5", refreshInterval},
			{"Eurostat down again", "", "2023 : 7,5", refreshInterval},
			{"Eurostat back sooner than the next refresh", figureOfFrance("7.6"), "2023 : 7,6", firstRetry},
		} {
			answer.Store(step.answer)
			time.Sleep(step.after)
			if got := lastFigure(t, pack); got != step.want {
				t.Errorf("%s: %q, want %q", step.name, got, step.want)
			}
		}
	})
}

func TestKeepUpToDateSpacesOutItsRetries(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var reads atomic.Int32
		pack := newPack(func(request *http.Request) string {
			if strings.Contains(request.URL.Path, "/une_rt_a/A.Y15-74.") {
				reads.Add(1)
			}
			if strings.Contains(request.URL.Path, "/ilc_li02/") {
				return ""
			}
			return figureOfFrance("7.4")
		})
		go pack.KeepUpToDate(t.Context())

		time.Sleep(24 * time.Hour)

		// 0, 5, 15, 35 and 75 minutes, then every hour.
		if got := reads.Load(); got != 27 {
			t.Errorf("an indicator was read %d times in a day while another failed, want 27", got)
		}
	})
}
