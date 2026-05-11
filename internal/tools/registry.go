// Package tools holds the tool registry and individual tool handlers exposed
// to the LLM.
//
// Each handler is a small function that takes a JSON input and returns a
// string (typically also JSON) to feed back as a tool_result. Registering new
// tools is intentionally easy — drop a file in this package and call
// Registry.Register() from the wiring code.
package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/llm"
)

// Tool is one entry in the registry.
type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Handle      func(ctx context.Context, input json.RawMessage) (string, error)
}

// Registry maps tool names to handlers and preserves registration order so
// the LLM sees a stable tool list (important for prompt caching).
type Registry struct {
	tools map[string]Tool
	order []string
}

func NewRegistry() *Registry { return &Registry{tools: map[string]Tool{}} }

// Register adds a tool. Last-write wins on duplicates so wiring code can
// replace a handler in tests if needed.
func (r *Registry) Register(t Tool) {
	if _, exists := r.tools[t.Name]; !exists {
		r.order = append(r.order, t.Name)
	}
	r.tools[t.Name] = t
}

// ToolDefs returns the definitions in registration order, ready to hand to the
// LLM client.
func (r *Registry) ToolDefs() []llm.ToolDef {
	out := make([]llm.ToolDef, 0, len(r.order))
	for _, n := range r.order {
		t := r.tools[n]
		out = append(out, llm.ToolDef{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
	}
	return out
}

// Names returns the registered tool names in registration order.
func (r *Registry) Names() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// Dispatch invokes the named tool with the given JSON input.
func (r *Registry) Dispatch(ctx context.Context, name string, input json.RawMessage) (string, error) {
	t, ok := r.tools[name]
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	return t.Handle(ctx, input)
}

// jsonString is a small helper for tool handlers that want to return a JSON
// string regardless of marshal failure. We never return an unmarshalled value
// to the model — tool_result is a string slot.
func jsonString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
