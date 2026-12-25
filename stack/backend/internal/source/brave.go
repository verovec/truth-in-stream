package source

import (
	"context"
	"net/url"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

// oldestPageDay starts the searched range early enough to keep the old articles
// that newspapers have put online with their first publication date.
const oldestPageDay = "1970-01-01"

// LimitBraveToDebate restricts a Brave search to pages published before the
// run's debate date, if it has one. Brave only takes a closed range of days,
// which must not end before it starts, even for a debate older than that.
func LimitBraveToDebate(ctx context.Context, query url.Values) {
	debateDate := domain.DebateDateFrom(ctx)
	if debateDate.IsZero() {
		return
	}
	dayBefore := debateDate.AddDate(0, 0, -1).Format(time.DateOnly)
	query.Set("freshness", min(oldestPageDay, dayBefore)+"to"+dayBefore)
}
