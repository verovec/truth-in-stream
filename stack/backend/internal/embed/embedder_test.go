package embed

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/verovec/truth-in-stream/backend/internal/config"
)

// recordingTransport keeps the last request instead of sending it.
type recordingTransport struct {
	url           string
	authorization string
	body          embedRequest
}

func (r *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	r.url = request.URL.String()
	r.authorization = request.Header.Get("Authorization")
	if err := json.NewDecoder(request.Body).Decode(&r.body); err != nil {
		return nil, err
	}
	return nil, errors.New("not sent")
}

func TestNewEmbedderUsesItsSettings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		settings          config.Embedding
		wantURL           string
		wantAuthorization string
		wantModel         string
		wantDimension     int
	}{
		{
			name:              "Voyage",
			settings:          config.Embedding{APIKey: "key", Model: "voyage-4-lite", Dim: 1024},
			wantURL:           defaultBaseURL,
			wantAuthorization: "Bearer key",
			wantModel:         "voyage-4-lite",
			wantDimension:     1024,
		},
		{
			name:              "the local server, which never gets the Voyage key",
			settings:          config.Embedding{LocalURL: "http://embedding-server:8080", APIKey: "key", Model: "voyage-4-large", Dim: 1024},
			wantURL:           "http://embedding-server:8080/v1/embeddings",
			wantAuthorization: "Bearer ",
			wantModel:         "voyage-4-nano-query",
			wantDimension:     localModelDim,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sent := &recordingTransport{}
			_, _ = NewEmbedder(tt.settings, &http.Client{Transport: sent}).EmbedQueries(t.Context(), []string{"x"})
			if sent.url != tt.wantURL || sent.authorization != tt.wantAuthorization {
				t.Errorf("sent to %q with authorization %q, want %q with %q", sent.url, sent.authorization, tt.wantURL, tt.wantAuthorization)
			}
			if sent.body.Model != tt.wantModel || sent.body.OutputDimension != tt.wantDimension {
				t.Errorf("asked for %d values of %q, want %d of %q", sent.body.OutputDimension, sent.body.Model, tt.wantDimension, tt.wantModel)
			}
		})
	}
}

func TestNewEmbedderKeepsTheStoredDimension(t *testing.T) {
	t.Parallel()
	server := newEmbeddingServer(t)
	embeddings, err := NewEmbedder(config.Embedding{LocalURL: server.url, Dim: localTestDim}, nil).EmbedQueries(t.Context(), []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(embeddings[0]) != localTestDim {
		t.Errorf("got %d values, want %d", len(embeddings[0]), localTestDim)
	}
}
