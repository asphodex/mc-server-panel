// Package llm is a minimal streaming client for OpenAI-compatible chat
// completion APIs (DeepSeek, Ollama, vLLM, ...). Reasoning models are
// supported via the DeepSeek-style `reasoning_content` delta field.
package llm

import (
	"encoding/json"
	"strconv"
)

// Provider is one configured LLM endpoint. Kind is "openai" (the only kind
// implemented so far); an "anthropic" driver can be added later.
type Provider struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	BaseURL string   `json:"baseUrl"`
	APIKey  string   `json:"apiKey"`
	Models  []string `json:"models"`
}

// Config is the panel-wide LLM configuration stored in settings.
type Config struct {
	Providers []Provider `json:"providers"`
	// AutoCompactTokens is the estimated prompt size at which the studio agent
	// compacts the chat history mid-run (0 = default).
	AutoCompactTokens int `json:"autoCompactTokens,omitempty"`
}

// FindModel locates the provider that serves the given model id. When model is
// empty, the first provider/model pair is returned.
func (c *Config) FindModel(model string) (Provider, string, bool) {
	for _, p := range c.Providers {
		for _, m := range p.Models {
			if model == "" || m == model {
				return p, m, true
			}
		}
	}
	return Provider{}, "", false
}

// Message is one chat message in the provider-neutral format.
type Message struct {
	Role       string     // system | user | assistant | tool
	Content    string     // text content
	ToolCalls  []ToolCall // assistant messages that invoked tools
	ToolCallID string     // set on tool-role messages
}

// ToolCall is a single function invocation requested by the model.
type ToolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"args"` // raw JSON arguments
}

// Tool describes a callable function offered to the model.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON schema of the arguments object
}

// Request is a single chat completion call.
type Request struct {
	Model     string
	Messages  []Message
	Tools     []Tool
	MaxTokens int
}

// Event is a streaming callback payload.
type Event struct {
	Type string // text | reasoning | tool_call
	Text string
	Call *ToolCall
}

// Result summarizes a finished completion.
type Result struct {
	Text         string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string // stop | tool_calls | length | ...
	InputTokens  int
	OutputTokens int
}

// EstimateTokens gives a rough token count for context-usage display
// (~4 characters per token).
func EstimateTokens(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content) / 4
		for _, tc := range m.ToolCalls {
			n += (len(tc.Name) + len(tc.Args)) / 4
		}
		n += 4
	}
	return n
}

// Truncate limits s to max bytes, marking the cut.
func Truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... [truncated, " + itoa(len(s)-max) + " bytes omitted]"
}

// TruncateHead keeps the tail of s (useful for build logs).
func TruncateHead(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return "... [truncated, " + itoa(len(s)-max) + " bytes omitted]\n" + s[len(s)-max:]
}

func itoa(n int) string { return strconv.Itoa(n) }
