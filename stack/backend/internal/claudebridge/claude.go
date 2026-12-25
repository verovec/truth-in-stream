// Package claudebridge answers the backend's Anthropic API calls and web searches
// with the Claude Code CLI installed on this machine, so both run on the operator's
// own Claude subscription instead of an API key. It never reads the sign-in: the CLI
// handles it.
package claudebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// callTimeout stops a CLI that hangs; a normal call takes a few seconds.
	callTimeout = time.Minute
	// The limits on calls at once protect this machine: each running CLI takes about
	// 150 MB. Searches, which are slow, have their own so that verdicts never wait for them.
	maxParallelAnswers  = 8
	maxParallelSearches = 6
	// killGracePeriod bounds how long a stopped CLI may keep its pipes open.
	killGracePeriod = 2 * time.Second
)

// Question is one structured question for Claude: the answer is a JSON object
// matching the input schema of AnswerTool.
type Question struct {
	Model      string
	Effort     string
	System     string
	User       string
	AnswerTool Tool
	// SearchesWeb lets Claude search the web before it answers.
	SearchesWeb bool
}

// Claude asks questions through the Claude Code CLI, one short-lived process per
// question.
type Claude struct {
	binary      string
	emptyDir    string
	callTimeout time.Duration
	plan        *planGuard
	answerSlots chan struct{}
	searchSlots chan struct{}
}

// NewClaude returns a Claude that runs binary and refuses new questions once a
// usage window of the subscription reaches maxPlanUse (0 to 1). The CLI scans the
// folder it starts in, so emptyDir keeps each call fast.
func NewClaude(binary, emptyDir string, maxPlanUse float64) *Claude {
	return &Claude{
		binary:      binary,
		emptyDir:    emptyDir,
		callTimeout: callTimeout,
		plan:        &planGuard{maxUse: maxPlanUse},
		answerSlots: make(chan struct{}, maxParallelAnswers),
		searchSlots: make(chan struct{}, maxParallelSearches),
	}
}

// Ask returns Claude's answer as raw JSON. Canceling ctx stops the CLI.
// The CLI already retries Claude's temporary errors, so callers should not.
func (c *Claude) Ask(ctx context.Context, question Question) (json.RawMessage, error) {
	report, err := c.ask(ctx, question)
	if err != nil {
		return nil, err
	}
	return report.answer()
}

// ask waits for a free slot, then runs the CLI while the plan allows it.
func (c *Claude) ask(ctx context.Context, question Question) (cliReport, error) {
	slots := c.answerSlots
	if question.SearchesWeb {
		slots = c.searchSlots
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return cliReport{}, ctx.Err()
	}
	if err := c.plan.check(time.Now()); err != nil {
		return cliReport{}, err
	}
	report, err := c.run(ctx, question)
	c.plan.record(report.rateLimit)
	return report, err
}

// run starts the CLI and waits for its result. The report still carries the usage
// when the call fails.
func (c *Claude) run(ctx context.Context, question Question) (cliReport, error) {
	ctx, cancel := context.WithTimeout(ctx, c.callTimeout)
	defer cancel()

	command := exec.CommandContext(ctx, c.binary, cliArguments(question)...)
	command.Env = subscriptionEnvironment(os.Environ())
	command.Dir = c.emptyDir
	command.Stdin = strings.NewReader(question.User)
	command.WaitDelay = killGracePeriod
	var stderr bytes.Buffer
	command.Stderr = &stderr

	output, runErr := command.Output()
	report := readReport(output)
	if ctx.Err() != nil {
		return report, fmt.Errorf("claude call stopped: %w", ctx.Err())
	}
	if report.result == nil {
		return report, fmt.Errorf("claude gave no result (%v): %s", runErr, strings.TrimSpace(stderr.String()))
	}
	return report, nil
}

// cliArguments asks for one structured answer, with no saved session and no tool but
// the web search, when the question allows it.
// --safe-mode leaves out the operator's CLAUDE.md, hooks, plugins and MCP servers.
// --restricted leaves out their settings, and stops an "@/path" in a claim, which is
// untrusted text, from pulling in a local file. --disable-slash-commands stops a claim
// starting with "/config" from changing them.
func cliArguments(question Question) []string {
	tools := ""
	if question.SearchesWeb {
		tools = "WebSearch"
	}
	return []string{
		"--print",
		"--model", question.Model,
		"--effort", question.Effort,
		"--system-prompt", question.System,
		"--json-schema", string(question.AnswerTool.InputSchema),
		"--output-format", "stream-json", "--verbose",
		"--tools", tools,
		"--allowedTools", tools,
		"--safe-mode",
		"--restricted",
		"--disable-slash-commands",
		"--no-session-persistence",
	}
}

// subscriptionEnvironment drops the variables that would make the CLI bill an API
// key or another provider instead of using the subscription sign-in.
func subscriptionEnvironment(environment []string) []string {
	kept := make([]string, 0, len(environment)+1)
	for _, variable := range environment {
		if strings.HasPrefix(variable, "ANTHROPIC_") || strings.HasPrefix(variable, "CLAUDE_CODE_USE_") {
			continue
		}
		kept = append(kept, variable)
	}
	return append(kept, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
}
