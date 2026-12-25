package embed

import (
	"context"
	"net/http"

	"github.com/verovec/truth-in-stream/backend/internal/config"
)

// Embedder turns texts into vectors: the Voyage Client, the Local model, and the
// Deterministic placeholder all satisfy it.
type Embedder interface {
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	EmbedQueries(ctx context.Context, texts []string) ([][]float32, error)
}

// NewEmbedder builds the embedder that settings select: the local embedding server
// when it has an address, Voyage otherwise. A nil httpClient takes the default one.
func NewEmbedder(settings config.Embedding, httpClient *http.Client) Embedder {
	if settings.LocalURL != "" {
		return NewLocal(settings.LocalURL, settings.Dim, httpClient)
	}
	return New(Config{APIKey: settings.APIKey, Model: settings.Model, Dim: settings.Dim, HTTPClient: httpClient})
}
