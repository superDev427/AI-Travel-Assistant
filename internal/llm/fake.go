package llm

import (
	"context"
	"errors"
	"sync"
)

// FakeClient is a scripted Client used by tests. Each call to StreamChat
// consumes the next "turn" from Script; a turn is a function that inspects the
// incoming request and returns the sequence of events to emit. This lets the
// integration tests drive realistic tool-call traces (geocode → weather →
// flights → ...) without going to Anthropic.
type FakeClient struct {
	mu     sync.Mutex
	Script []TurnFunc
	pos    int
}

// TurnFunc decides what events to emit for one StreamChat call. The function
// receives the full ChatRequest so it can branch on the latest user/tool
// content, mimicking how the real model would.
type TurnFunc func(req ChatRequest) []Event

// NewFakeClient constructs a fake with the given turn script.
func NewFakeClient(script ...TurnFunc) *FakeClient {
	return &FakeClient{Script: append([]TurnFunc(nil), script...)}
}

// AppendTurn lets tests grow the script dynamically.
func (f *FakeClient) AppendTurn(t TurnFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Script = append(f.Script, t)
}

// Calls returns how many times StreamChat has been invoked (useful for asserting on history-recall behaviour).
func (f *FakeClient) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pos
}

func (f *FakeClient) StreamChat(ctx context.Context, req ChatRequest) (<-chan Event, error) {
	f.mu.Lock()
	if f.pos >= len(f.Script) {
		f.mu.Unlock()
		return nil, errors.New("fake llm: script exhausted")
	}
	turn := f.Script[f.pos]
	f.pos++
	f.mu.Unlock()

	events := turn(req)
	ch := make(chan Event, len(events)+1)
	go func() {
		defer close(ch)
		hasStop := false
		for _, ev := range events {
			if ev.Type == EventStop {
				hasStop = true
			}
			select {
			case <-ctx.Done():
				return
			case ch <- ev:
			}
		}
		if !hasStop {
			ch <- Event{Type: EventStop, StopReason: "end_turn"}
		}
	}()
	return ch, nil
}

// --- helpers used by tests to compose scripts ------------------------------

// TextTurn emits the text chunks then a stop=end_turn event.
func TextTurn(chunks ...string) TurnFunc {
	return func(_ ChatRequest) []Event {
		out := make([]Event, 0, len(chunks)+1)
		for _, c := range chunks {
			out = append(out, Event{Type: EventTextDelta, TextDelta: c})
		}
		out = append(out, Event{Type: EventStop, StopReason: "end_turn"})
		return out
	}
}

// ToolCallTurn emits an optional preamble of text plus a single tool_use
// block, then a stop=tool_use event.
func ToolCallTurn(preamble, toolUseID, toolName, toolInput string) TurnFunc {
	return func(_ ChatRequest) []Event {
		out := make([]Event, 0, 3)
		if preamble != "" {
			out = append(out, Event{Type: EventTextDelta, TextDelta: preamble})
		}
		out = append(out, Event{
			Type:      EventToolUse,
			ToolUseID: toolUseID,
			ToolName:  toolName,
			ToolInput: []byte(toolInput),
		})
		out = append(out, Event{Type: EventStop, StopReason: "tool_use"})
		return out
	}
}
