package claudebridge

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/verovec/truth-in-stream/backend/internal/llm"
)

const testToken = "bridge-token"

// fakeAsker answers every question the same way and remembers the last one.
type fakeAsker struct {
	answer   string
	err      error
	question Question
	calls    int
}

func (f *fakeAsker) Ask(_ context.Context, question Question) (json.RawMessage, error) {
	f.question = question
	f.calls++
	return json.RawMessage(f.answer), f.err
}

type verdict struct {
	Credible bool `json:"credible"`
}

var verdictRequest = llm.Request{
	System:    "You judge claims.",
	User:      "Le chômage a baissé.",
	MaxTokens: 64,
	Tool: llm.Tool{
		Name:        "record_verdict",
		Description: "Records whether the claim is credible.",
		Properties:  map[string]any{"credible": map[string]any{"type": "boolean"}},
		Required:    []string{"credible"},
	},
}

// newBackendClient returns the backend's own Anthropic client, sent to a bridge in
// front of asker the way docker-compose.claude.yml does it.
func newBackendClient(t *testing.T, asker Asker) *llm.Client {
	t.Helper()
	bridge := httptest.NewServer(NewHandler(asker, nil, testToken, slog.New(slog.DiscardHandler)))
	t.Cleanup(bridge.Close)
	t.Setenv("ANTHROPIC_BASE_URL", bridge.URL)
	client, err := llm.NewClient(llm.Config{Provider: llm.ProviderAnthropic, APIKey: testToken, Model: "haiku"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestBackendClientGetsItsAnswerThroughTheBridge(t *testing.T) {
	asker := &fakeAsker{answer: `{"credible":true}`}
	client := newBackendClient(t, asker)

	got, err := llm.Classify[verdict](t.Context(), client, verdictRequest)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Credible {
		t.Error("the answer was lost on the way back")
	}
	if asker.question.Model != "haiku" || asker.question.Effort != quickEffort || asker.question.User != verdictRequest.User {
		t.Errorf("question = %+v", asker.question)
	}
	if !strings.HasPrefix(asker.question.System, verdictRequest.System) || !strings.Contains(asker.question.System, verdictRequest.Tool.Description) {
		t.Errorf("system prompt = %q", asker.question.System)
	}
	if !strings.Contains(string(asker.question.AnswerTool.InputSchema), `"credible"`) {
		t.Errorf("answer schema = %s", asker.question.AnswerTool.InputSchema)
	}
}

func TestSecondOpinionThinksLonger(t *testing.T) {
	asker := &fakeAsker{answer: `{"credible":true}`}
	client := newBackendClient(t, asker)

	if _, err := llm.Reason[verdict](t.Context(), client, verdictRequest); err != nil {
		t.Fatal(err)
	}
	if asker.question.Effort != deliberateEffort {
		t.Errorf("effort = %q, want %q", asker.question.Effort, deliberateEffort)
	}
}

func TestBackendClientDoesNotRetryFailedCalls(t *testing.T) {
	asker := &fakeAsker{err: ErrPlanLimit}
	client := newBackendClient(t, asker)

	if _, err := llm.Classify[verdict](t.Context(), client, verdictRequest); err == nil {
		t.Fatal("want the failure")
	}
	if asker.calls != 1 {
		t.Errorf("claude was asked %d times, want 1", asker.calls)
	}
}

func TestHandlerRefusals(t *testing.T) {
	const validBody = `{"model":"haiku","messages":[{"content":[{"text":"x"}]}],"tools":[{"name":"t","input_schema":{}}]}`
	tests := []struct {
		name  string
		token string
		body  string
		err   error
		want  int
	}{
		{name: "wrong token", token: "guess", body: validBody, want: http.StatusUnauthorized},
		{name: "not JSON", token: testToken, body: "hello", want: http.StatusBadRequest},
		{name: "too long", token: testToken, body: strings.Repeat(" ", maxRequestBytes) + validBody, want: http.StatusBadRequest},
		{name: "no tool", token: testToken, body: `{"messages":[{}]}`, want: http.StatusBadRequest},
		{name: "claude failed", token: testToken, body: validBody, err: errors.New("boom"), want: http.StatusFailedDependency},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(&fakeAsker{answer: "{}", err: tt.err}, nil, testToken, slog.New(slog.DiscardHandler))
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/messages", strings.NewReader(tt.body))
			request.Header.Set("X-Api-Key", tt.token)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Errorf("status = %d, want %d: %s", response.Code, tt.want, response.Body)
			}
		})
	}
}
