package claudebridge

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// maxSearchCount is Brave's own limit.
const maxSearchCount = 20

type searchResponse struct {
	Web searchResults `json:"web"`
}

type searchResults struct {
	Results []searchResult `json:"results"`
}

type searchResult struct {
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	Description   string   `json:"description"`
	ExtraSnippets []string `json:"extra_snippets"`
}

// searchHandler answers "?q=<statement>&count=<pages>" as Brave does.
func searchHandler(searcher Searcher, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		statement := r.URL.Query().Get("q")
		count, err := strconv.Atoi(r.URL.Query().Get("count"))
		if statement == "" || err != nil || count < 1 || count > maxSearchCount {
			writeError(w, http.StatusBadRequest, "a search needs q, and count from 1 to 20")
			return
		}

		startedAt := time.Now()
		pages, err := searcher.Search(r.Context(), statement, count)
		logger := logger.With(slog.Int64("duration_ms", time.Since(startedAt).Milliseconds()))
		if err != nil {
			logger.WarnContext(r.Context(), "web search failed", slog.Any("err", err))
			writeError(w, claudeFailedStatus, err.Error())
			return
		}
		logger.InfoContext(r.Context(), "web search answered", slog.Int("pages", len(pages)))
		writeJSON(w, http.StatusOK, newSearchResponse(pages))
	}
}

// newSearchResponse gives a page's own passages, or Claude's excerpt without them.
func newSearchResponse(pages []Page) searchResponse {
	results := make([]searchResult, len(pages))
	for i, page := range pages {
		results[i] = searchResult{Title: page.Title, URL: page.URL, ExtraSnippets: page.Passages}
		if len(page.Passages) == 0 {
			results[i].Description = page.Excerpt
		}
	}
	return searchResponse{Web: searchResults{Results: results}}
}
