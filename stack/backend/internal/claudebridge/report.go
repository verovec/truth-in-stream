package claudebridge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
)

// cliReport is what one CLI run printed that matters here. result is nil when the
// CLI stopped before giving one.
type cliReport struct {
	rateLimit rateLimit
	result    *cliEvent
	// toolResults is the raw text the CLI's tools returned, such as a web search.
	toolResults string
}

// cliEvent is one line of the CLI's stream-json output: each Type fills its own
// fields.
type cliEvent struct {
	Type string `json:"type"`

	// Set on "rate_limit_event".
	RateLimit rateLimit `json:"rate_limit_info"`

	// Set on "user", which carries what a tool returned.
	Message json.RawMessage `json:"message"`

	// Set on "result", the closing event.
	Outcome          string          `json:"subtype"`
	IsError          bool            `json:"is_error"`
	Text             string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// readReport picks the usage, the tool results and the result out of the CLI output.
// Lines that are not events are ignored.
func readReport(output []byte) cliReport {
	var report cliReport
	for line := range bytes.Lines(output) {
		var event cliEvent
		if json.Unmarshal(line, &event) != nil {
			continue
		}
		switch event.Type {
		case "rate_limit_event":
			report.rateLimit = event.RateLimit
		case "user":
			report.toolResults += string(event.Message)
		case "result":
			report.result = &event
		}
	}
	return report
}

func (r cliReport) answer() (json.RawMessage, error) {
	if r.result.IsError {
		return nil, fmt.Errorf("claude failed: %s", cmp.Or(r.result.Text, r.result.Outcome))
	}
	if !bytes.HasPrefix(r.result.StructuredOutput, []byte("{")) {
		return nil, errors.New("claude answered without the requested structure")
	}
	return r.result.StructuredOutput, nil
}
