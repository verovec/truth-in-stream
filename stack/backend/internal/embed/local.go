package embed

import (
	"context"
	"fmt"
	"net/http"

	"golang.org/x/text/unicode/norm"

	"github.com/verovec/truth-in-stream/backend/internal/config"
)

// localModelDim is the width of the vectors voyage-4-nano returns. The model is
// trained so that the first values of a vector work alone, so Local keeps only as
// many as the store holds. They are not of unit length, which cosine distance
// ignores.
const localModelDim = 2048

// Local embeds on this machine with voyage-4-nano, the open-weight model of the
// Voyage 4 family. The family shares one vector space, so these vectors can be
// compared with those voyage-4-large has already stored.
//
// The embedding server (stack/ml/embedding-server) runs the model twice, so that
// a bulk ingestion of documents never delays the queries of a live session.
type Local struct {
	documentModel *Client
	queryModel    *Client
	dim           int
}

// NewLocal builds an embedder over the embedding server at serverURL, returning
// vectors of dim values. A nil httpClient takes the default one.
func NewLocal(serverURL string, dim int, httpClient *http.Client) *Local {
	// The server speaks the same protocol as Voyage, and ignores the fields it
	// does not know, output_dimension included: it always returns full vectors.
	newClient := func(side string) *Client {
		return New(Config{
			Model:      config.LocalEmbeddingModel + "-" + side,
			Dim:        localModelDim,
			BaseURL:    serverURL + "/v1/embeddings",
			HTTPClient: httpClient,
		})
	}
	return &Local{
		documentModel: newClient("document"),
		queryModel:    newClient("query"),
		dim:           dim,
	}
}

// The instructions voyage-4-nano was trained to read before each text. They stand
// for the input_type of the Voyage API, which adds them itself.
const (
	documentInstruction = "Represent the document for retrieval: "
	queryInstruction    = "Represent the query for retrieving supporting documents: "
)

// EmbedDocuments embeds texts for storage.
func (l *Local) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	return l.embedEach(ctx, l.documentModel, documentInstruction, texts)
}

// EmbedQueries embeds texts for retrieval.
func (l *Local) EmbedQueries(ctx context.Context, texts []string) ([][]float32, error) {
	return l.embedEach(ctx, l.queryModel, queryInstruction, texts)
}

// embedEach sends one text per request: it is as fast as a batch on a CPU, and
// the time a request takes does not grow with the number of texts.
func (l *Local) embedEach(ctx context.Context, model *Client, instruction string, texts []string) ([][]float32, error) {
	embeddings := make([][]float32, len(texts))
	for i, text := range texts {
		// The model's own tokenizer composes accents; the embedding server does not.
		// The instruction replaces the input type, left empty.
		prompt := instruction + norm.NFC.String(text)
		fullEmbedding, err := model.embed(ctx, []string{prompt}, "")
		if err != nil {
			return nil, fmt.Errorf("local embedding server: %w", err)
		}
		embeddings[i] = fullEmbedding[0][:l.dim]
	}
	return embeddings, nil
}
