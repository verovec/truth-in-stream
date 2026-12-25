package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/claimtype"
	"github.com/verovec/truth-in-stream/backend/internal/config"
	"github.com/verovec/truth-in-stream/backend/internal/domain"
	"github.com/verovec/truth-in-stream/backend/internal/service"
	"github.com/verovec/truth-in-stream/backend/internal/source"
)

func TestLiveAllowedOrigins(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cors string
		want []string
	}{
		{name: "empty enforces same-origin only", cors: "", want: nil},
		{name: "derives the dev frontend host", cors: "http://localhost:3000", want: []string{"localhost:3000"}},
		{name: "keeps host and port from an https origin", cors: "https://app.example.com:8443", want: []string{"app.example.com:8443"}},
		{name: "a value without a scheme yields no host", cors: "localhost:3000", want: nil},
		{name: "a single-slash typo yields no host", cors: "http:/localhost:3000", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := liveAllowedOrigins(tc.cors); !slices.Equal(got, tc.want) {
				t.Errorf("liveAllowedOrigins(%q) = %v, want %v", tc.cors, got, tc.want)
			}
		})
	}
}

// stubSegmentMatcher is the fallback passed to buildVerifyMatcher; its identity is
// what the inactive-path assertion checks for.
type stubSegmentMatcher struct{}

func (stubSegmentMatcher) Match(context.Context, string) (service.MatchResult, error) {
	return service.MatchResult{}, nil
}

// validMatchCfg is a Match configuration NewMatcher accepts, so the active branch
// builds without tripping matcher validation.
func validMatchCfg() config.Match {
	return config.Match{
		TopK:                  5,
		ScoreThreshold:        0.5,
		EvidenceTopK:          5,
		EvidenceThreshold:     0.6,
		MaxResults:            5,
		EmbedConcurrency:      4,
		Timeout:               time.Second,
		ConfidenceClusterSize: 5,
		ConfidenceLeadWeight:  1,
		ConfidenceBodyWeight:  0.6,
	}
}

func TestBuildVerifyMatcherInactiveReturnsFallback(t *testing.T) {
	t.Parallel()
	fallback := stubSegmentMatcher{}
	got, err := buildVerifyMatcher(config.VerifyPath{}, validMatchCfg(), config.Rerank{}, nil, nil, fallback, nil)
	if err != nil {
		t.Fatalf("buildVerifyMatcher: %v", err)
	}
	if got != service.SegmentMatcher(fallback) {
		t.Error("inactive verify path must return the fallback matcher unchanged")
	}
}

func TestBuildVerifyMatcherActiveBuildsDedicatedMatcher(t *testing.T) {
	t.Parallel()
	fallback := stubSegmentMatcher{}
	cfg := config.VerifyPath{Enabled: true, APIKey: "sk-test", RetrievalThreshold: 0.45}
	got, err := buildVerifyMatcher(cfg, validMatchCfg(), config.Rerank{}, nil, nil, fallback, nil)
	if err != nil {
		t.Fatalf("buildVerifyMatcher: %v", err)
	}
	if got == nil {
		t.Fatal("active verify path must build a matcher")
	}
	if got == service.SegmentMatcher(fallback) {
		t.Error("active verify path must build a dedicated matcher, not reuse the fallback")
	}
}

// stubVotingStore satisfies the voting pack's store dependency; buildRouter only
// wires it, so no lookup is ever made in these tests.
type stubVotingStore struct{}

func (stubVotingStore) LookupVotingRecords(context.Context, string, string, time.Time) ([]domain.VotingRecord, error) {
	return nil, nil
}

// TestBuildRouterWebSearchKeyOptional pins the degradation contract VER-230's
// default-on political mode depends on: an unset WEBSEARCH_API_KEY drops the web
// pack instead of refusing to wire the router, while a set key with malformed
// tuning still fails fast so a typo is never read as "web search absent".
func TestBuildRouterWebSearchKeyOptional(t *testing.T) {
	political := config.Political{Enabled: true, RouterMinResults: 1}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	officialStats := newOfficialStats(http.DefaultTransport, logger)

	t.Run("missing key degrades to the keyless packs", func(t *testing.T) {
		t.Setenv("WEBSEARCH_API_KEY", "")
		if _, err := buildRouter(political, officialStats, stubVotingStore{}, logger); err != nil {
			t.Fatalf("buildRouter without a web-search key should degrade, not fail: %v", err)
		}
	})

	t.Run("set key wires the web pack", func(t *testing.T) {
		t.Setenv("WEBSEARCH_API_KEY", "test-token")
		if _, err := buildRouter(political, officialStats, stubVotingStore{}, logger); err != nil {
			t.Fatalf("buildRouter: %v", err)
		}
	})

	t.Run("set key with malformed tuning fails fast", func(t *testing.T) {
		t.Setenv("WEBSEARCH_API_KEY", "test-token")
		t.Setenv("WEBSEARCH_TIMEOUT", "not-a-duration")
		if _, err := buildRouter(political, officialStats, stubVotingStore{}, logger); err == nil {
			t.Fatal("a malformed WEBSEARCH_TIMEOUT should fail fast")
		}
	})
}

// unemploymentOfFrance answers every Eurostat request with the same figure.
type unemploymentOfFrance struct{}

func (unemploymentOfFrance) RoundTrip(*http.Request) (*http.Response, error) {
	body := io.NopCloser(strings.NewReader("TIME_PERIOD,OBS_VALUE,geo\n2023,7.4,FR\n"))
	return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
}

// TestBuildPoliticalConfigOffersTheOfficialIndicators guards the wiring between the catalog
// and the classifier, which chooses among its names.
func TestBuildPoliticalConfigOffersTheOfficialIndicators(t *testing.T) {
	request := make(chan string, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		request <- string(body)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(model.Close)
	t.Setenv("ANTHROPIC_BASE_URL", model.URL)
	logger := slog.New(slog.DiscardHandler)
	political, err := buildPoliticalConfig(t.Context(), config.VerifyPath{LLMSelection: config.LLMSelection{Provider: "anthropic"}, Enabled: true, APIKey: "sk-test"},
		config.Political{Enabled: true, RouterMinResults: 1}, newOfficialStats(unemploymentOfFrance{}, logger), nil, logger)
	if err != nil {
		t.Fatal(err)
	}

	political.Classifier.Classify(t.Context(), "le chômage est à 7,4 %")

	body := <-request
	for _, name := range []string{"taux de chômage des 15-24 ans", "Pays-Bas"} {
		if !strings.Contains(body, name) {
			t.Errorf("the classifier does not offer %q", name)
		}
	}
}

// TestBuildPoliticalConfigAnswersWithOfficialFigures guards the background read: without
// it, the server would start and never give an official figure.
func TestBuildPoliticalConfigAnswersWithOfficialFigures(t *testing.T) {
	t.Setenv("WEBSEARCH_API_KEY", "")
	t.Setenv("PRESS_API_KEY", "")
	synctest.Test(t, func(t *testing.T) {
		logger := slog.New(slog.DiscardHandler)
		political, err := buildPoliticalConfig(t.Context(), config.VerifyPath{LLMSelection: config.LLMSelection{Provider: "anthropic"}, Enabled: true, APIKey: "sk-test"},
			config.Political{Enabled: true, RouterMinResults: 1}, newOfficialStats(unemploymentOfFrance{}, logger), nil, logger)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		hints := map[string]string{source.HintIndicator: "taux de chômage", source.HintCountry: "France"}
		evidence, err := political.Retriever.Retrieve(t.Context(), "le chômage est à 7,4 %", claimtype.Statistic, hints)
		if err != nil {
			t.Fatal(err)
		}
		if len(evidence) != 1 || !strings.Contains(evidence[0].Passage, "2023 : 7,4") {
			t.Errorf("evidence = %+v, want the official figure", evidence)
		}
	})
}
