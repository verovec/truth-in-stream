// Package officialstats retrieves official statistics as evidence for the fact-check
// verify path. Its defining job is to return the surrounding series, not just
// the cited point: a verifier can only flag a cherry-picked timeframe if it can
// see the adjacent periods.
//
// The figures listed in catalog.go are read from Eurostat in the background, so a
// claim never waits for them. The statistics ingested into the evidence corpus are listed
// elsewhere (internal/stats and internal/source/sdmx).
package officialstats

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/source"
	"github.com/verovec/truth-in-stream/backend/internal/stats/eurostat"
)

const (
	// refreshInterval is how often the figures are read again. Eurostat revises them a few
	// times a year.
	refreshInterval = 24 * time.Hour
	// firstRetry is the wait after a failed read, short because claims may have no figures
	// until the next one. It doubles with each failure in a row, up to maxRetry.
	firstRetry = 5 * time.Minute
	maxRetry   = time.Hour
	// indicatorTimeout bounds the read of one indicator, retries included, so that a hanging
	// one does not keep the others from being read.
	indicatorTimeout = 30 * time.Second
)

// Pack answers claims with the official figures it keeps in memory. It satisfies
// source.Retriever.
type Pack struct {
	client *eurostat.Client
	logger *slog.Logger

	mu sync.RWMutex
	// byIndicator holds a passage by indicator name, then by country name.
	byIndicator map[string]evidenceByCountry
}

// evidenceByCountry holds the figures of one indicator.
type evidenceByCountry map[string]source.Evidence

// New builds a pack that reads its figures with client. It has none until KeepUpToDate runs.
func New(client *eurostat.Client, logger *slog.Logger) *Pack {
	return &Pack{client: client, logger: logger, byIndicator: make(map[string]evidenceByCountry)}
}

// Kind reports the source family that the router asks for statistics.
func (p *Pack) Kind() source.Kind { return source.KindStats }

// Retrieve returns the figures of the hinted indicator for the hinted country, preceded by
// those of France, which debates compare it with. A query without a known indicator and
// country gets no evidence (not an error).
func (p *Pack) Retrieve(_ context.Context, q source.Query) ([]source.Evidence, error) {
	p.mu.RLock()
	byCountry := p.byIndicator[q.Hints[source.HintIndicator]]
	p.mu.RUnlock()

	country := q.Hints[source.HintCountry]
	evidence, ok := byCountry[country]
	if !ok {
		return nil, nil
	}
	if country == france {
		return []source.Evidence{evidence}, nil
	}
	return []source.Evidence{byCountry[france], evidence}, nil
}

// KeepUpToDate reads the figures of the catalog now, then at every refreshInterval until ctx
// ends, sooner after a failure.
func (p *Pack) KeepUpToDate(ctx context.Context) {
	retry := firstRetry
	for {
		wait := refreshInterval
		if err := p.Refresh(ctx); err == nil {
			retry = firstRetry
		} else if ctx.Err() == nil {
			p.logger.WarnContext(ctx, "official figures not all refreshed", slog.Any("err", err))
			wait = retry
			retry = min(2*retry, maxRetry)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Refresh reads every indicator of the catalog once. An indicator that cannot be read keeps
// its earlier figures, and the error names it.
func (p *Pack) Refresh(ctx context.Context) error {
	var errs []error
	for name, indicator := range indicators {
		byCountry, err := p.readIndicator(ctx, name, indicator)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		p.mu.Lock()
		p.byIndicator[name] = byCountry
		p.mu.Unlock()
	}
	return errors.Join(errs...)
}
