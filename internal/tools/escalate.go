package tools

import (
	"context"
	"encoding/json"
	"fmt"
)

// EscalateName is the registered name of the escalate tool. Exported so the
// agent can detect when this tool was called and apply the session-level
// side-effects (mark escalated, emit SSE event).
const EscalateName = "escalate_to_human"

// EscalationInput is what the model passes when calling escalate_to_human.
// Exported so the agent can decode it for its side-effects.
type EscalationInput struct {
	Reason  string `json:"reason"`
	Summary string `json:"summary"`
}

func RegisterEscalateTool(r *Registry) {
	r.Register(Tool{
		Name: EscalateName,
		Description: "Hand the conversation off to a human travel agent. Call this when: " +
			"(a) the user explicitly asks to speak to a human, " +
			"(b) the user is upset or frustrated after a failed attempt, " +
			"(c) the question is outside travel planning + agency FAQs (payments processing, refund approval, legal, medical, anything else), " +
			"or (d) lookup_faq returns matched=false for a policy/process question that the user is insistent on getting answered. " +
			"After calling this tool, your reply should be a short handoff message — do not attempt further actions.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"reason": map[string]any{
					"type":        "string",
					"description": "Short reason category (e.g. \"user requested human\", \"out-of-scope\", \"refund approval needed\").",
				},
				"summary": map[string]any{
					"type":        "string",
					"description": "One-paragraph context summary the human agent can read to pick up the case.",
				},
			},
			"required": []string{"reason", "summary"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in EscalationInput
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.Reason == "" {
				in.Reason = "user requested human"
			}
			// Side-effects (marking the session escalated, emitting the SSE
			// event) live in the agent loop. The tool only returns a
			// human-readable confirmation back to the model.
			return jsonString(map[string]any{
				"status":  "escalated",
				"reason":  in.Reason,
				"message": "Your case has been escalated. A human travel agent will follow up shortly.",
			})
		},
	})
}
