package officialstats

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/source"
	"github.com/verovec/truth-in-stream/backend/internal/stats"
	"github.com/verovec/truth-in-stream/backend/internal/stats/eurostat"
)

// firstYear covers the years debates refer to, and is early enough to expose a cherry-picked
// one.
const firstYear = "1996"

// readIndicator asks Eurostat for an indicator, for every country in one request, and
// returns a passage for each country.
func (p *Pack) readIndicator(ctx context.Context, name string, indicator officialIndicator) (evidenceByCountry, error) {
	ctx, cancel := context.WithTimeout(ctx, indicatorTimeout)
	defer cancel()
	observations, err := p.client.FetchObservations(ctx, eurostat.Query{
		Dataset:     indicator.dataset,
		Key:         indicator.key,
		StartPeriod: firstYear,
		EndPeriod:   strconv.Itoa(time.Now().Year()),
	})
	if err != nil {
		return nil, err
	}
	figures := make(map[string][]eurostat.Observation)
	for _, observation := range observations {
		if country, ok := countryNames[observation.CountryCode]; ok {
			figures[country] = append(figures[country], observation)
		}
	}
	if len(figures[france]) == 0 {
		return nil, fmt.Errorf("eurostat: no figure for France in %s", indicator.dataset)
	}

	byCountry := make(evidenceByCountry, len(figures))
	for country, countryFigures := range figures {
		byCountry[country] = newEvidence(name+" : "+country, indicator, countryFigures)
	}
	return byCountry, nil
}

// newEvidence describes figures, which are those of one country and never empty.
func newEvidence(title string, indicator officialIndicator, figures []eurostat.Observation) source.Evidence {
	seriesID := indicator.dataset + "/" + indicator.key + figures[0].CountryCode
	return source.Evidence{
		ID:      source.NewEvidenceID(source.KindStatsEurostat, seriesID, 0),
		Passage: passage(title, indicator.note, figures),
		Source: source.Source{
			Name: "Eurostat",
			URL:  "https://ec.europa.eu/eurostat/databrowser/view/" + indicator.dataset + "/default/table?lang=fr",
			Date: figures[0].Updated,
		},
	}
}

// passage lists the yearly figures from the oldest to the newest, under what they measure. It
// says where they stop, so that the verifier does not judge the present on the last one, and
// why a year may be missing, so that it does not take a gap for a choice.
func passage(title, note string, figures []eurostat.Observation) string {
	figures = slices.SortedFunc(slices.Values(figures), byPeriod)
	var text strings.Builder
	fmt.Fprintf(&text, "%s\n%s\nDernière année publiée : %s. Ces chiffres ne disent rien des mois suivants."+
		" Une année absente n'a pas de chiffre dans cette série d'Eurostat.", title, note, figures[len(figures)-1].Period)
	for _, figure := range figures {
		text.WriteString("\n" + figure.Period + " : " + stats.FormatFigure(figure.Figure))
		if figure.SeriesBreak {
			text.WriteString(" (rupture de série : comparer avec prudence aux années précédentes)")
		}
	}
	return text.String()
}

func byPeriod(a, b eurostat.Observation) int { return cmp.Compare(a.Period, b.Period) }
