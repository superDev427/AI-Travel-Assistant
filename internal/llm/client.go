// Package llm defines the agent's view of the language model.
//
// The interface is deliberately narrow: one streaming entry point that accepts
// a fully-built conversation + tool list and returns a channel of events
// (text deltas, completed tool calls, stop reasons). Two implementations live
// in this package — a real one backed by the Anthropic SDK and a deterministic
// "fake" used by integration tests to script tool-call sequences without
// hitting the network.
package llm

import (
	"context"
	"encoding/json"
)

// Client is the agent's only window onto the LLM.
type Client interface {
	StreamChat(ctx context.Context, req ChatRequest) (<-chan Event, error)
}

// ChatRequest is everything the model needs to produce the next assistant
// turn: the prior conversation, the available tools, and a system prompt.
type ChatRequest struct {
	System    string
	Tools     []ToolDef
	Messages  []Message
	MaxTokens int
}

// ToolDef describes one tool the model may call. InputSchema is a JSON Schema
// (as a Go map so the agent can build it programmatically and still hand it
// straight to the SDK).
type ToolDef struct {
	Name        string
	Description string
	InputSchema map[string]any
}

// Role of a message author. Mirrors the Anthropic API.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn. Content is a slice so tool_use and tool_result blocks
// can be interleaved with text.
type Message struct {
	Role    Role
	Content []ContentBlock
}

// BlockType discriminates ContentBlock variants.
type BlockType string

const (
	BlockText       BlockType = "text"
	BlockToolUse    BlockType = "tool_use"
	BlockToolResult BlockType = "tool_result"
)

// ContentBlock is a tagged union over the three block kinds we use. The
// non-applicable fields are zero — straightforward to (de)serialise as JSON
// for storage in chat_messages.content_json.
type ContentBlock struct {
	Type BlockType `json:"type"`

	// text
	Text string `json:"text,omitempty"`

	// tool_use
	ToolUseID string          `json:"tool_use_id,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
	ToolInput json.RawMessage `json:"tool_input,omitempty"`

	// tool_result
	ToolResultID      string `json:"tool_result_id,omitempty"`
	ToolResultContent string `json:"tool_result_content,omitempty"`
	ToolResultIsError bool   `json:"tool_result_is_error,omitempty"`
}

// EventType discriminates Event variants on the stream channel.
type EventType string

const (
	EventTextDelta  EventType = "text_delta"   // partial assistant text
	EventToolUse    EventType = "tool_use"     // a complete tool_use block is now known
	EventStop       EventType = "stop"         // the assistant turn finished cleanly
	EventError      EventType = "error"        // unrecoverable failure mid-stream
)

// Event is one notification on the stream returned by StreamChat. Consumers
// switch on Type.
type Event struct {
	Type EventType

	// EventTextDelta
	TextDelta string

	// EventToolUse
	ToolUseID string
	ToolName  string
	ToolInput json.RawMessage

	// EventStop
	StopReason string

	// EventError
	Err error
}
