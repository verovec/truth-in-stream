package verify

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/domain"
)

func TestBuildPromptLabelsDatedPassages(t *testing.T) {
	t.Parallel()
	prompt := buildPrompt(time.Time{}, "Le chomage a baisse en 2024.", []Passage{
		{ID: "ev:1:0", Text: "Le taux de chomage recule a 7,3% fin 2024.", Date: "2024-12-31"},
		{ID: "ev:2:0", Text: "Le chomage de longue duree reste stable."},
	})

	if !strings.Contains(prompt, "[evidence_id: ev:1:0 | date: 2024-12-31]") {
		t.Errorf("dated passage header missing its date label:\n%s", prompt)
	}
	if !strings.Contains(prompt, "[evidence_id: ev:2:0]") {
		t.Errorf("undated passage header changed:\n%s", prompt)
	}
	if strings.Contains(prompt, "ev:2:0 | date") {
		t.Errorf("undated passage grew a date label:\n%s", prompt)
	}
}

func TestBuildPromptStatesTheDebateDate(t *testing.T) {
	t.Parallel()
	debateDate := time.Date(2022, 4, 20, 0, 0, 0, 0, time.UTC)
	const claimDateSentence = "The claim was made on 2022-04-20."

	if prompt := buildPrompt(debateDate, "Le chomage baisse.", nil); !strings.Contains(prompt, claimDateSentence) {
		t.Errorf("prompt does not state the debate date:\n%s", prompt)
	}
	if prompt := buildPrompt(time.Time{}, "Le chomage baisse.", nil); strings.Contains(prompt, "The claim was made on") {
		t.Errorf("prompt mentions a debate date although the mode is off:\n%s", prompt)
	}
}

func TestEveryVerifierSendsTheDebateDate(t *testing.T) {
	t.Parallel()
	debateDate := time.Date(2022, 4, 20, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		newClient func(*testing.T, http.HandlerFunc) *Client
		verify    func(context.Context, *Client) error
	}{
		{name: "first pass", newClient: newTestClient, verify: func(ctx context.Context, c *Client) error {
			_, err := c.Verify(ctx, "Le chomage baisse.", nil)
			return err
		}},
		{name: "second pass", newClient: newReasonTestClient, verify: func(ctx context.Context, c *Client) error {
			_, err := c.Reverify(ctx, "Le chomage baisse.", nil)
			return err
		}},
		{name: "political", newClient: newPoliticalTestClient, verify: func(ctx context.Context, c *Client) error {
			_, err := c.VerifyPolitical(ctx, "Le chomage baisse.", nil)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sent := make(chan string, 1)
			client := tt.newClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				sent <- string(body)
				w.WriteHeader(http.StatusBadRequest)
			})
			if err := tt.verify(domain.WithDebateDate(t.Context(), debateDate), client); err == nil {
				t.Error("the refused request must return an error")
			}
			if body := <-sent; !strings.Contains(body, "The claim was made on 2022-04-20.") {
				t.Errorf("the request does not state the debate date:\n%s", body)
			}
		})
	}
}
