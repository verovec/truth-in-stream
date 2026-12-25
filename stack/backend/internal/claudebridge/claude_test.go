package claudebridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var testQuestion = Question{
	Model:      "haiku",
	Effort:     "low",
	System:     "You judge claims.",
	User:       "Le chômage a baissé.",
	AnswerTool: Tool{InputSchema: json.RawMessage(`{"type":"object"}`)},
}

// newFakeClaude returns a Claude whose CLI is a shell script, and the folder the
// script runs in.
func newFakeClaude(t *testing.T, script string) (claude *Claude, workDir string) {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	workDir = t.TempDir()
	return NewClaude(binary, workDir, 0.9), workDir
}

func TestAskSendsTheQuestionAndReturnsTheAnswer(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "must-not-be-billed")
	claude, workDir := newFakeClaude(t, `
cat > stdin.txt
printf '%s\n' "$@" > arguments.txt
env > environment.txt
echo '{"type":"system","subtype":"init"}'
echo '{"type":"result","is_error":false,"result":"","structured_output":{"verdict":"credible"}}'
`)

	answer, err := claude.Ask(t.Context(), testQuestion)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer) != `{"verdict":"credible"}` {
		t.Errorf("answer = %s", answer)
	}
	if got := readFile(t, workDir, "stdin.txt"); got != testQuestion.User {
		t.Errorf("stdin = %q, want the user message", got)
	}
	arguments := strings.Split(readFile(t, workDir, "arguments.txt"), "\n")
	for _, want := range []string{"haiku", "low", "You judge claims.", `{"type":"object"}`} {
		if !slices.Contains(arguments, want) {
			t.Errorf("arguments miss %q", want)
		}
	}
	if strings.Contains(readFile(t, workDir, "environment.txt"), "must-not-be-billed") {
		t.Error("the CLI received the API key")
	}
}

// The flags that keep Claude away from this machine's files and settings, and from
// tools, are only visible here: the CLI answers without them too.
func TestCLIArgumentsAllowNothingButTheAnswer(t *testing.T) {
	arguments := func(tools string) []string {
		return []string{
			"--print", "--model", "haiku", "--effort", "low", "--system-prompt", "You judge claims.",
			"--json-schema", `{"type":"object"}`, "--output-format", "stream-json", "--verbose",
			"--tools", tools, "--allowedTools", tools,
			"--safe-mode", "--restricted", "--disable-slash-commands", "--no-session-persistence",
		}
	}
	if got, want := cliArguments(testQuestion), arguments(""); !slices.Equal(got, want) {
		t.Errorf("arguments = %q, want %q", got, want)
	}
	search := testQuestion
	search.SearchesWeb = true
	if got, want := cliArguments(search), arguments("WebSearch"); !slices.Equal(got, want) {
		t.Errorf("arguments of a search = %q, want %q", got, want)
	}
}

func TestSubscriptionEnvironmentDropsOtherWaysToPay(t *testing.T) {
	got := subscriptionEnvironment([]string{"HOME=/home/me", "ANTHROPIC_API_KEY=key", "CLAUDE_CODE_USE_BEDROCK=1"})
	if want := []string{"HOME=/home/me", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}; !slices.Equal(got, want) {
		t.Errorf("environment = %q, want %q", got, want)
	}
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestAskReportsFailures(t *testing.T) {
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{
			name:    "claude reports an error",
			script:  `echo '{"type":"result","is_error":true,"result":"Not logged in"}'; exit 1`,
			wantErr: "Not logged in",
		},
		{
			name:    "answer without structure",
			script:  `echo '{"type":"result","is_error":false,"result":"Sure!"}'`,
			wantErr: "without the requested structure",
		},
		{
			name:    "null answer",
			script:  `echo '{"type":"result","is_error":false,"structured_output":null}'`,
			wantErr: "without the requested structure",
		},
		{
			name:    "crash",
			script:  `echo 'unknown option' >&2; exit 2`,
			wantErr: "unknown option",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claude, _ := newFakeClaude(t, tt.script)
			_, err := claude.Ask(t.Context(), testQuestion)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestAskStopsACallThatHangs(t *testing.T) {
	claude, _ := newFakeClaude(t, "exec sleep 30")
	claude.callTimeout = 50 * time.Millisecond

	if _, err := claude.Ask(t.Context(), testQuestion); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the deadline", err)
	}
}

func TestAskDoesNotWaitForWhatTheCLILeavesRunning(t *testing.T) {
	claude, _ := newFakeClaude(t, "sleep 30 &\nexec sleep 30")
	claude.callTimeout = 50 * time.Millisecond

	startedAt := time.Now()
	if _, err := claude.Ask(t.Context(), testQuestion); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the deadline", err)
	}
	if waited := time.Since(startedAt); waited > 10*time.Second {
		t.Errorf("waited %s for a program the CLI left running", waited)
	}
}

func TestAskStopsWhenTheCallerGivesUp(t *testing.T) {
	claude, _ := newFakeClaude(t, "exec sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	startedAt := time.Now()
	_, err := claude.Ask(ctx, testQuestion)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the deadline", err)
	}
	if waited := time.Since(startedAt); waited > 10*time.Second {
		t.Errorf("waited %s for a canceled call", waited)
	}
}

func TestAskPausesOnceThePlanShareIsUsed(t *testing.T) {
	claude, workDir := newFakeClaude(t, `
echo run >> runs.txt
echo '{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"seven_day":{"utilization":0.93,"resetsAt":4102444800}}}}'
echo '{"type":"result","is_error":false,"structured_output":{}}'
`)

	if _, err := claude.Ask(t.Context(), testQuestion); err != nil {
		t.Fatalf("the call that reaches the limit still has its answer: %v", err)
	}
	if _, err := claude.Ask(t.Context(), testQuestion); !errors.Is(err, ErrPlanLimit) {
		t.Errorf("error = %v, want ErrPlanLimit", err)
	}
	if runs := strings.Count(readFile(t, workDir, "runs.txt"), "run"); runs != 1 {
		t.Errorf("the CLI ran %d times, want 1", runs)
	}
}

func TestAskCountsTheUsageOfCanceledCalls(t *testing.T) {
	claude, _ := newFakeClaude(t, `
echo '{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.95,"resetsAt":4102444800}}}}'
exec sleep 30
`)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	if _, err := claude.Ask(ctx, testQuestion); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want the deadline", err)
	}
	if _, err := claude.Ask(t.Context(), testQuestion); !errors.Is(err, ErrPlanLimit) {
		t.Errorf("error = %v, want ErrPlanLimit", err)
	}
}

func TestPlanGuardPausesUntilTheReset(t *testing.T) {
	const reset = 1_800_000_000
	tests := []struct {
		name  string
		limit rateLimit
	}{
		{name: "one window is used up", limit: rateLimit{Windows: map[string]usageWindow{
			"five_hour": {Utilization: 0.95, ResetsAt: reset},
			"seven_day": {Utilization: 0.40, ResetsAt: reset + 3600},
		}}},
		{name: "two windows are used up", limit: rateLimit{Windows: map[string]usageWindow{
			"five_hour": {Utilization: 0.95, ResetsAt: reset - 3600},
			"seven_day": {Utilization: 0.95, ResetsAt: reset},
		}}},
		{name: "claude refuses while a window is used up", limit: rateLimit{Status: "rejected", ResetsAt: reset, Windows: map[string]usageWindow{
			"five_hour": {Utilization: 1, ResetsAt: reset - 3600},
		}}},
		{name: "claude refuses", limit: rateLimit{Status: "rejected", ResetsAt: reset}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			guard := &planGuard{maxUse: 0.9}
			guard.record(tt.limit)
			guard.record(rateLimit{Status: "allowed", ResetsAt: reset - 1})
			if err := guard.check(time.Unix(reset-1, 0)); !errors.Is(err, ErrPlanLimit) {
				t.Errorf("before the reset: error = %v, want ErrPlanLimit", err)
			}
			if err := guard.check(time.Unix(reset, 0)); err != nil {
				t.Errorf("after the reset: %v", err)
			}
		})
	}
}

func TestAskWaitsForAFreeSlot(t *testing.T) {
	claude, workDir := newFakeClaude(t, "echo run >> runs.txt")
	for range maxParallelAnswers {
		claude.answerSlots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	if _, err := claude.Ask(ctx, testQuestion); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the deadline", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "runs.txt")); err == nil {
		t.Error("the CLI ran without a free slot")
	}
}

func TestAskFreesItsSlotAndIgnoresBusySearches(t *testing.T) {
	claude, _ := newFakeClaude(t, `echo '{"type":"result","structured_output":{}}'`)
	for range maxParallelSearches {
		claude.searchSlots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	for range maxParallelAnswers + 1 {
		if _, err := claude.Ask(ctx, testQuestion); err != nil {
			t.Fatal(err)
		}
	}
}
