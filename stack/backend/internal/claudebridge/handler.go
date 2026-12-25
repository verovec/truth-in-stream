package claudebridge

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

const (
	maxRequestBytes = 4 << 20
	// claudeFailedStatus is one the Anthropic SDK does not retry: the CLI has
	// already done its own retries.
	claudeFailedStatus = http.StatusFailedDependency
)

// Asker answers one structured question.
type Asker interface {
	Ask(ctx context.Context, question Question) (json.RawMessage, error)
}

// Searcher finds web pages about a statement.
type Searcher interface {
	Search(ctx context.Context, statement string, count int) ([]Page, error)
}

// NewHandler serves the parts of two APIs the backend uses: Anthropic's messages,
// with one user message and one tool whose input carries the answer, and Brave's web
// search. Callers must send token as their API key.
func NewHandler(asker Asker, searcher Searcher, token string, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /v1/messages", requireToken("X-Api-Key", token, messagesHandler(asker, logger)))
	mux.Handle("GET /web/search", requireToken("X-Subscription-Token", token, searchHandler(searcher, logger)))
	return mux
}

func requireToken(header, token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received := r.Header.Get(header)
		if subtle.ConstantTimeCompare([]byte(received), []byte(token)) != 1 {
			writeError(w, http.StatusUnauthorized, "wrong bridge token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func messagesHandler(asker Asker, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request messagesRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes)).Decode(&request); err != nil {
			writeError(w, http.StatusBadRequest, "unreadable request: "+err.Error())
			return
		}
		question, err := request.question()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		answer, err := askAndLog(r.Context(), asker, question, logger)
		if err != nil {
			writeError(w, claudeFailedStatus, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, newMessagesResponse(question, answer))
	}
}

func askAndLog(ctx context.Context, asker Asker, question Question, logger *slog.Logger) (json.RawMessage, error) {
	startedAt := time.Now()
	answer, err := asker.Ask(ctx, question)
	logger = logger.With(
		slog.String("tool", question.AnswerTool.Name),
		slog.String("model", question.Model),
		slog.Int64("duration_ms", time.Since(startedAt).Milliseconds()),
	)
	if err != nil {
		logger.WarnContext(ctx, "claude call failed", slog.Any("err", err))
		return nil, err
	}
	logger.InfoContext(ctx, "claude call answered")
	return answer, nil
}
