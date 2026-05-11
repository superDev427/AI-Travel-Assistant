// Package agent owns the tool-calling loop that bridges the LLM stream to the
// HTTP/SSE handler.
//
// The flow is:
//
//	load history → call LLM (streaming) → forward text deltas to SSE →
//	collect tool_use blocks → dispatch tools locally → append tool_result
//	blocks to history → call LLM again → repeat until end_turn (or escalation,
//	or the safety-cap on iterations).
//
// Every assistant turn and every tool_result is persisted to chat_messages in
// its structured form so the next /chat request can replay the conversation
// exactly. This file is the most important hand-authored piece of the project
// — most behavioural guarantees (faithfulness, escalation, no-fabrication of
// tool-derived data) are enforced here in concert with system_prompt.go.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/xm/travel-assistant/internal/domain"
	"github.com/xm/travel-assistant/internal/llm"
	"github.com/xm/travel-assistant/internal/storage/repos"
	"github.com/xm/travel-assistant/internal/tools"
)

// EventType discriminates SSE-bound events.
type EventType string

const (
	EventDelta     EventType = "delta"     // partial assistant text
	EventTool      EventType = "tool"      // a tool started or finished
	EventEscalated EventType = "escalated" // the session has been handed off to a human
	EventDone      EventType = "done"      // assistant turn finished cleanly
	EventError     EventType = "error"     // unrecoverable failure mid-turn
)

// Event is one notification on the agent's output channel. The HTTP layer
// serializes these as SSE events.
type Event struct {
	Type             EventType
	Text             string
	ToolName         string
	ToolStatus       string // "running" | "ok" | "error"
	EscalationReason string
	Err              error
}

// Agent owns the loop. It is safe for concurrent use — every Run() call gets
// its own goroutine and channel.
type Agent struct {
	LLM           llm.Client
	Tools         *tools.Registry
	Chat          *repos.ChatRepo
	Logger        *slog.Logger
	MaxIterations int   // safety cap on the tool-call loop per turn
	MaxTokens     int   // forwarded to LLM
	HistoryLimit  int   // most recent N messages replayed; 0 = no truncation
	Clock         func() time.Time
}

// New builds an Agent with sensible defaults.
func New(client llm.Client, reg *tools.Registry, chat *repos.ChatRepo, logger *slog.Logger) *Agent {
	if logger == nil {
		logger = slog.Default()
	}
	return &Agent{
		LLM:           client,
		Tools:         reg,
		Chat:          chat,
		Logger:        logger,
		MaxIterations: 8,
		MaxTokens:     4096,
		HistoryLimit:  24,
		Clock:         time.Now,
	}
}

// Run executes one user turn. It assumes session already exists; the caller is
// responsible for creating the session row.
//
// The user message is persisted first, then the loop runs. Returns a channel
// the HTTP layer drains until it's closed.
func (a *Agent) Run(ctx context.Context, sessionID, userMessage string) <-chan Event {
	out := make(chan Event, 32)
	go a.run(ctx, sessionID, userMessage, out)
	return out
}

func (a *Agent) run(ctx context.Context, sessionID, userMessage string, out chan<- Event) {
	defer close(out)

	emitErr := func(err error) {
		a.Logger.Error("agent error", "session_id", sessionID, "err", err)
		select {
		case out <- Event{Type: EventError, Err: err}:
		case <-ctx.Done():
		}
	}

	// 1. Persist the user message.
	userBlocks := []llm.ContentBlock{{Type: llm.BlockText, Text: userMessage}}
	if err := a.appendMessage(ctx, sessionID, domain.RoleUser, userBlocks); err != nil {
		emitErr(fmt.Errorf("persist user message: %w", err))
		return
	}

	// 2. Load full history and convert to LLM messages.
	history, err := a.loadHistory(ctx, sessionID)
	if err != nil {
		emitErr(fmt.Errorf("load history: %w", err))
		return
	}

	system := systemPrompt(a.Clock())
	toolDefs := a.Tools.ToolDefs()

	for iter := 0; iter < a.MaxIterations; iter++ {
		stream, err := a.LLM.StreamChat(ctx, llm.ChatRequest{
			System:    system,
			Tools:     toolDefs,
			Messages:  history,
			MaxTokens: a.MaxTokens,
		})
		if err != nil {
			emitErr(fmt.Errorf("llm stream: %w", err))
			return
		}

		var (
			assistantText string
			toolUses      []llm.ContentBlock
			stopReason    string
		)

		// Drain one assistant turn from the LLM.
	drain:
		for {
			select {
			case <-ctx.Done():
				emitErr(ctx.Err())
				return
			case ev, ok := <-stream:
				if !ok {
					break drain
				}
				switch ev.Type {
				case llm.EventTextDelta:
					assistantText += ev.TextDelta
					select {
					case out <- Event{Type: EventDelta, Text: ev.TextDelta}:
					case <-ctx.Done():
						emitErr(ctx.Err())
						return
					}
				case llm.EventToolUse:
					input := ev.ToolInput
					if len(input) == 0 {
						input = json.RawMessage("{}")
					}
					toolUses = append(toolUses, llm.ContentBlock{
						Type:      llm.BlockToolUse,
						ToolUseID: ev.ToolUseID,
						ToolName:  ev.ToolName,
						ToolInput: input,
					})
					select {
					case out <- Event{Type: EventTool, ToolName: ev.ToolName, ToolStatus: "running"}:
					case <-ctx.Done():
						emitErr(ctx.Err())
						return
					}
				case llm.EventStop:
					stopReason = ev.StopReason
				case llm.EventError:
					emitErr(ev.Err)
					return
				}
			}
		}

		// 3. Persist the assistant turn (text + tool_use blocks).
		asstBlocks := make([]llm.ContentBlock, 0, 1+len(toolUses))
		if assistantText != "" {
			asstBlocks = append(asstBlocks, llm.ContentBlock{Type: llm.BlockText, Text: assistantText})
		}
		asstBlocks = append(asstBlocks, toolUses...)
		if len(asstBlocks) > 0 {
			if err := a.appendMessage(ctx, sessionID, domain.RoleAssistant, asstBlocks); err != nil {
				emitErr(fmt.Errorf("persist assistant: %w", err))
				return
			}
			history = append(history, llm.Message{Role: llm.RoleAssistant, Content: asstBlocks})
		}

		// 4. If the model didn't call any tools, the turn is over.
		if len(toolUses) == 0 {
			a.Logger.Debug("turn finished without tool calls", "session_id", sessionID, "stop_reason", stopReason)
			break
		}

		// 5. Dispatch each tool, build tool_result blocks, watch for escalation.
		resultBlocks := make([]llm.ContentBlock, 0, len(toolUses))
		escalated := false
		var escalationReason string
		for _, call := range toolUses {
			result, err := a.Tools.Dispatch(ctx, call.ToolName, call.ToolInput)
			status := "ok"
			isErr := false
			if err != nil {
				status = "error"
				isErr = true
				result, _ = jsonString(map[string]any{"error": err.Error()})
				a.Logger.Warn("tool error",
					"session_id", sessionID, "tool", call.ToolName, "err", err)
			}
			select {
			case out <- Event{Type: EventTool, ToolName: call.ToolName, ToolStatus: status}:
			case <-ctx.Done():
				emitErr(ctx.Err())
				return
			}
			resultBlocks = append(resultBlocks, llm.ContentBlock{
				Type:              llm.BlockToolResult,
				ToolResultID:      call.ToolUseID,
				ToolResultContent: result,
				ToolResultIsError: isErr,
			})

			if call.ToolName == tools.EscalateName && !isErr {
				escalated = true
				var in tools.EscalationInput
				_ = json.Unmarshal(call.ToolInput, &in)
				escalationReason = in.Reason
			}
		}

		// 6. Persist the tool_result message and append to history.
		if err := a.appendMessage(ctx, sessionID, domain.RoleUser, resultBlocks); err != nil {
			emitErr(fmt.Errorf("persist tool results: %w", err))
			return
		}
		history = append(history, llm.Message{Role: llm.RoleUser, Content: resultBlocks})

		// 7. If escalation fired, mark the session and emit the SSE event. We
		//    still loop one more time so the model can produce its handoff
		//    sentence (and that final response is persisted normally).
		if escalated {
			if err := a.Chat.MarkEscalated(ctx, sessionID); err != nil {
				a.Logger.Error("mark escalated", "session_id", sessionID, "err", err)
			}
			select {
			case out <- Event{Type: EventEscalated, EscalationReason: escalationReason}:
			case <-ctx.Done():
				emitErr(ctx.Err())
				return
			}
		}

		if a.HistoryLimit > 0 && len(history) > a.HistoryLimit {
			history = history[len(history)-a.HistoryLimit:]
		}
	}

	select {
	case out <- Event{Type: EventDone}:
	case <-ctx.Done():
	}
}

// loadHistory reads chat_messages and decodes content_json into llm.Message
// values. Tool_use and tool_result blocks must round-trip faithfully so the
// model sees the same conversation the next call would.
func (a *Agent) loadHistory(ctx context.Context, sessionID string) ([]llm.Message, error) {
	rows, err := a.Chat.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]llm.Message, 0, len(rows))
	for _, m := range rows {
		var blocks []llm.ContentBlock
		if err := json.Unmarshal(m.ContentJSON, &blocks); err != nil {
			return nil, fmt.Errorf("decode message %d: %w", m.ID, err)
		}
		role := llm.RoleUser
		if m.Role == domain.RoleAssistant {
			role = llm.RoleAssistant
		}
		out = append(out, llm.Message{Role: role, Content: blocks})
	}
	if a.HistoryLimit > 0 && len(out) > a.HistoryLimit {
		out = out[len(out)-a.HistoryLimit:]
	}
	return out, nil
}

func (a *Agent) appendMessage(ctx context.Context, sessionID string, role domain.Role, blocks []llm.ContentBlock) error {
	if len(blocks) == 0 {
		return nil
	}
	b, err := json.Marshal(blocks)
	if err != nil {
		return err
	}
	return a.Chat.AppendMessage(ctx, sessionID, role, b)
}

func jsonString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SerializeBlocks marshals a content block slice for storage. Exposed for
// tests that pre-seed chat_messages.
func SerializeBlocks(blocks []llm.ContentBlock) ([]byte, error) {
	return json.Marshal(blocks)
}

var _ = errors.New // keep errors imported for future use
