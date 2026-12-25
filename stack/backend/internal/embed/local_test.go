package embed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const localTestDim = 2

// embeddingServer stands in for the local embedding server: it records every
// request and returns, for each text, a full-width vector starting with 3, 4.
type embeddingServer struct {
	url      string
	requests []sentText
}

type sentText struct{ Model, Text string }

func newEmbeddingServer(t *testing.T) *embeddingServer {
	t.Helper()
	fake := &embeddingServer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req embedRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if r.URL.Path != "/v1/embeddings" || len(req.Input) != 1 {
			t.Errorf("request to %s with %d texts, want /v1/embeddings with one", r.URL.Path, len(req.Input))
		}
		fake.requests = append(fake.requests, sentText{Model: req.Model, Text: req.Input[0]})

		embedding := make([]float32, localModelDim)
		embedding[0], embedding[1], embedding[2] = 3, 4, 12
		_ = json.NewEncoder(w).Encode(embedResponse{Data: []embedData{{Embedding: embedding}}})
	}))
	t.Cleanup(server.Close)
	fake.url = server.URL
	return fake
}

func TestLocalSendsEachSideToItsModel(t *testing.T) {
	t.Parallel()
	server := newEmbeddingServer(t)
	local := NewLocal(server.url, localTestDim, nil)

	documents, err := local.EmbedDocuments(t.Context(), []string{"one", "two"})
	if err != nil {
		t.Fatalf("EmbedDocuments: %v", err)
	}
	if len(documents) != 2 {
		t.Errorf("got %d document embeddings, want 2", len(documents))
	}
	if _, err := local.EmbedQueries(t.Context(), []string{"a query"}); err != nil {
		t.Fatalf("EmbedQueries: %v", err)
	}

	want := []sentText{
		{"voyage-4-nano-document", "Represent the document for retrieval: one"},
		{"voyage-4-nano-document", "Represent the document for retrieval: two"},
		{"voyage-4-nano-query", "Represent the query for retrieving supporting documents: a query"},
	}
	if diff := cmp.Diff(want, server.requests); diff != "" {
		t.Errorf("texts sent (-want +got):\n%s", diff)
	}
}

func TestLocalKeepsOnlyTheFirstValues(t *testing.T) {
	t.Parallel()
	local := NewLocal(newEmbeddingServer(t).url, localTestDim, nil)

	got, err := local.EmbedQueries(t.Context(), []string{"a query"})
	if err != nil {
		t.Fatalf("EmbedQueries: %v", err)
	}
	if want := [][]float32{{3, 4}}; !cmp.Equal(want, got) {
		t.Errorf("embedding = %v, want %v", got, want)
	}
}

func TestLocalComposesAccents(t *testing.T) {
	t.Parallel()
	server := newEmbeddingServer(t)
	local := NewLocal(server.url, localTestDim, nil)

	decomposed := "che\u0301mage"
	if _, err := local.EmbedQueries(t.Context(), []string{decomposed}); err != nil {
		t.Fatalf("EmbedQueries: %v", err)
	}
	if sent := server.requests[0].Text; !strings.HasSuffix(sent, "ch\u00e9mage") {
		t.Errorf("text sent = %q, want composed accents", sent)
	}
}
