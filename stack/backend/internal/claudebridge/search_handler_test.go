package claudebridge

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/verovec/truth-in-stream/backend/internal/source"
	"github.com/verovec/truth-in-stream/backend/internal/source/websearch"
)

type fakeSearcher struct {
	pages []Page
	err   error
}

func (f fakeSearcher) Search(context.Context, string, int) ([]Page, error) { return f.pages, f.err }

func newSearchBridge(t *testing.T, searcher Searcher) string {
	t.Helper()
	bridge := httptest.NewServer(NewHandler(nil, searcher, testToken, slog.New(slog.DiscardHandler)))
	t.Cleanup(bridge.Close)
	return bridge.URL + "/web/search"
}

// The backend's own web-search client is what must understand the bridge.
func TestBackendWebSearchReadsTheBridge(t *testing.T) {
	address := newSearchBridge(t, fakeSearcher{pages: []Page{
		{Title: "Lue", URL: "https://a.fr/1", Excerpt: "résumé", Passages: []string{"premier", "second"}},
		{Title: "Pas lue", URL: "https://b.fr/2", Excerpt: "résumé"},
	}})
	backend, err := websearch.New(websearch.Config{APIKey: testToken, BaseURL: address})
	if err != nil {
		t.Fatal(err)
	}

	evidence, err := backend.Retrieve(t.Context(), source.Query{Text: statement})
	if err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 2 {
		t.Fatalf("%d passages, want 2", len(evidence))
	}
	if got := evidence[0].Passage; got != "Lue\npremier\nsecond" {
		t.Errorf("a page that was read gives %q, want its own passages", got)
	}
	if got := evidence[1].Passage; got != "Pas lue\nrésumé" {
		t.Errorf("a page that was not read gives %q, want the excerpt", got)
	}
}

func TestSearchHandlerRefusals(t *testing.T) {
	tests := []struct {
		name       string
		token      string
		query      string
		searchErr  error
		wantStatus int
	}{
		{name: "wrong token", token: "other", query: "?q=a&count=5", wantStatus: http.StatusUnauthorized},
		{name: "no statement", token: testToken, query: "?count=5", wantStatus: http.StatusBadRequest},
		{name: "count too low", token: testToken, query: "?q=a&count=0", wantStatus: http.StatusBadRequest},
		{name: "count too high", token: testToken, query: "?q=a&count=21", wantStatus: http.StatusBadRequest},
		{name: "claude fails", token: testToken, query: "?q=a&count=5", searchErr: errors.New("no plan left"), wantStatus: claudeFailedStatus},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address := newSearchBridge(t, fakeSearcher{err: tt.searchErr})
			request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+tt.query, strings.NewReader(""))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-Subscription-Token", tt.token)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if response.StatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d", response.StatusCode, tt.wantStatus)
			}
		})
	}
}
