package embed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"time"
)

// RetryConfig tunes the rate-limit backoff. MaxAttempts counts the first try,
// so a value of 1 disables retrying. BaseDelay is the first backoff; each
// subsequent attempt doubles it up to MaxDelay, with full jitter applied so
// concurrent workers do not retry in lockstep. Logger, when set, receives a
// WARN line before every backoff so a throttled or stalled run is visible
// instead of silently waiting; WithRetry substitutes slog.Default for a nil
// Logger.
type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Logger      *slog.Logger
}

// docEmbedder is the document-embedding surface RetryClient decorates; every
// Embedder satisfies it. Keeping it unexported keeps the decorator's seam
// internal.
type docEmbedder interface {
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
}

// RetryClient decorates a document embedder with exponential backoff on
// transient failures: Voyage rate-limit (HTTP 429) responses, network timeouts
// (a single slow request must not abort a long resumable run), and a server that
// is down or failing (the local one may be restarting). Every other error -
// including other 4xx statuses - is returned immediately. Cancellation or expiry
// of the caller's context outranks any retry and is surfaced at once.
type RetryClient struct {
	inner  docEmbedder
	cfg    RetryConfig
	logger *slog.Logger
}

// defaultRetryBaseDelay is the floor for a misconfigured non-positive BaseDelay,
// keeping backoff from collapsing into a busy retry loop.
const defaultRetryBaseDelay = time.Second

// WithRetry wraps a document embedder so rate-limited calls are retried with
// jittered exponential backoff. The config is clamped to safe values: a
// non-positive MaxAttempts becomes one, a non-positive BaseDelay takes a
// one-second floor, and MaxDelay is never below BaseDelay - otherwise the
// doubling-then-cap would yield a zero delay and spin.
func WithRetry(inner docEmbedder, cfg RetryConfig) *RetryClient {
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 1
	}
	if cfg.BaseDelay <= 0 {
		cfg.BaseDelay = defaultRetryBaseDelay
	}
	if cfg.MaxDelay < cfg.BaseDelay {
		cfg.MaxDelay = cfg.BaseDelay
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &RetryClient{inner: inner, cfg: cfg, logger: logger}
}

// EmbedDocuments calls the wrapped embedder, retrying on transient failures
// (rate-limit responses, timeouts, and server failures) until it succeeds, the attempts
// are exhausted, or the context is canceled.
func (r *RetryClient) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	var lastErr error
	for attempt := 1; attempt <= r.cfg.MaxAttempts; attempt++ {
		reqStart := time.Now()
		out, err := r.inner.EmbedDocuments(ctx, texts)
		if err == nil {
			return out, nil
		}
		elapsed := time.Since(reqStart)
		// An expired or canceled caller context (a -max-duration budget or an
		// interrupt) outranks any retry: a request timeout that fires because the
		// parent deadline already passed must surface as the context error, not be
		// retried into a dead context.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !isRetriable(err) {
			return nil, err
		}
		lastErr = err
		if attempt == r.cfg.MaxAttempts {
			break
		}
		delay := r.delayFor(attempt, err)
		r.logger.WarnContext(ctx, "embedding request failed, backing off before retry",
			slog.Int("attempt", attempt),
			slog.Int("max_attempts", r.cfg.MaxAttempts),
			slog.String("reason", retryReason(err)),
			slog.Duration("elapsed", elapsed),
			slog.Duration("backoff", delay),
			slog.Any("err", err))
		if err := sleep(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("embed: giving up after %d attempts: %w", r.cfg.MaxAttempts, lastErr)
}

// retryReason names why a failed request is being retried, so the backoff log
// distinguishes provider throttling from a slow request. Each retriable case is
// matched explicitly; an unrecognized error logs "unknown" rather than being
// mislabeled, so a future retriable case surfaces instead of hiding as a timeout.
func retryReason(err error) string {
	switch {
	case isRateLimited(err):
		return "rate_limited"
	case isTimeout(err):
		return "timeout"
	case isServerFailure(err):
		return "server_failure"
	default:
		return "unknown"
	}
}

// delayFor chooses the wait before the next attempt. When the provider returned
// a 429 carrying a Retry-After, that server-requested back-off is honored as a
// floor (so pacing is adaptive to the provider rather than a fixed guess), plus
// a small jitter above it so a fleet of workers throttled by the same 429 does
// not retry in lockstep and re-trigger the limit; the whole thing is capped at
// MaxDelay so a hostile or stuck header cannot stall the run past its ceiling.
// Absent a usable Retry-After, it falls back to the jittered exponential backoff.
func (r *RetryClient) delayFor(attempt int, err error) time.Duration {
	ra := retryAfter(err)
	if ra <= 0 {
		return r.backoff(attempt)
	}
	if ra >= r.cfg.MaxDelay {
		return r.cfg.MaxDelay
	}
	// Spread retries over up to BaseDelay above the server's floor, bounded by the
	// remaining room under MaxDelay, so the wait stays in [ra, min(MaxDelay, ra+BaseDelay)].
	spread := r.cfg.BaseDelay
	if room := r.cfg.MaxDelay - ra; spread > room {
		spread = room
	}
	return ra + time.Duration(rand.Int64N(int64(spread)+1))
}

// retryAfter extracts the provider's requested back-off from a rate-limit error,
// or zero when err is not a 429 or carries no Retry-After.
func retryAfter(err error) time.Duration {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests {
		return apiErr.RetryAfter
	}
	return 0
}

// backoff returns the jittered delay before the attempt+1 try. The base delay
// doubles per attempt, capped at MaxDelay, then full jitter picks a point in
// [0, delay].
func (r *RetryClient) backoff(attempt int) time.Duration {
	delay := r.cfg.BaseDelay
	for range attempt - 1 {
		delay *= 2
		if delay >= r.cfg.MaxDelay {
			delay = r.cfg.MaxDelay
			break
		}
	}
	if delay <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(delay) + 1))
}

// isRetriable reports whether err is a transient failure worth another attempt:
// a Voyage rate-limit response or a server failure, timeouts included. The embed
// call is idempotent, so retrying a timeout risks only wasted spend, never bad
// data.
func isRetriable(err error) bool {
	return isRateLimited(err) || isServerFailure(err)
}

// isRateLimited reports whether err is a Voyage 429 response.
func isRateLimited(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests
}

// isTimeout reports whether err is a network timeout, including the
// http.Client.Timeout that fires while awaiting response headers. Detecting it
// via net.Error.Timeout is robust across Go versions, where such errors also
// satisfy errors.Is(err, context.DeadlineExceeded). A timeout produced because
// the caller's context already expired also matches here, so this MUST run
// after the ctx.Err() guard in EmbedDocuments, which short-circuits that case.
func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// isServerFailure reports whether the server is down or failing: a 5xx response,
// a response cut short, or any network error, timeouts included. http.Client
// reports a permanent failure, such as an invalid certificate, as a network error
// too: it is retried as well, and still surfaces once the attempts run out.
func isServerFailure(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= http.StatusInternalServerError
	}
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF)
}

// sleep waits for d or until ctx is canceled, returning the context error in
// the latter case.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
