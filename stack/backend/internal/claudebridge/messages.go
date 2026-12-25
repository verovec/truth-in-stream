package claudebridge

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Effort levels of the CLI: quick for the live classifiers, which force their
// tool, and deliberate for the second opinion, which lets the model think first.
const (
	quickEffort      = "low"
	deliberateEffort = "medium"
)

type messagesRequest struct {
	Model      string      `json:"model"`
	System     []textBlock `json:"system"`
	Messages   []message   `json:"messages"`
	Tools      []Tool      `json:"tools"`
	ToolChoice struct {
		Type string `json:"type"`
	} `json:"tool_choice"`
}

type message struct {
	Content []textBlock `json:"content"`
}

type textBlock struct {
	Text string `json:"text"`
}

// Tool is the one tool a request offers: its input carries the answer.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// question turns the forced tool call into a structured question: the tool's input
// schema becomes the answer's schema.
func (r messagesRequest) question() (Question, error) {
	if len(r.Messages) != 1 || len(r.Tools) != 1 {
		return Question{}, errors.New("the bridge supports exactly one message and one tool")
	}
	answerTool := r.Tools[0]
	effort := quickEffort
	if r.ToolChoice.Type == "auto" {
		effort = deliberateEffort
	}
	return Question{
		Model:      r.Model,
		Effort:     effort,
		System:     joinText(r.System) + "\n\nYour structured output is the input of the " + answerTool.Name + " tool: " + answerTool.Description,
		User:       joinText(r.Messages[0].Content),
		AnswerTool: answerTool,
	}, nil
}

func joinText(blocks []textBlock) string {
	texts := make([]string, len(blocks))
	for i, block := range blocks {
		texts[i] = block.Text
	}
	return strings.Join(texts, "\n\n")
}

type messagesResponse struct {
	Type       string         `json:"type"`
	Role       string         `json:"role"`
	Model      string         `json:"model"`
	StopReason string         `json:"stop_reason"`
	Content    []toolUseBlock `json:"content"`
}

type toolUseBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func newMessagesResponse(question Question, answer json.RawMessage) messagesResponse {
	return messagesResponse{
		Type:       "message",
		Role:       "assistant",
		Model:      question.Model,
		StopReason: "tool_use",
		Content:    []toolUseBlock{{Type: "tool_use", ID: "toolu_bridge", Name: question.AnswerTool.Name, Input: answer}},
	}
}

type errorResponse struct {
	Type  string      `json:"type"`
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, errorResponse{Type: "error", Error: errorDetail{Type: "api_error", Message: reason}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The caller hung up if this fails, so there is nobody left to tell.
	_ = json.NewEncoder(w).Encode(body)
}
