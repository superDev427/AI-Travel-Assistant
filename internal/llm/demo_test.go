package llm_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/xm/travel-assistant/internal/llm"
)

// TestDemoClient_KeywordRouting drives the demo client with representative
// user messages and asserts it picks the right tool. This is the demo's
// equivalent of the real-LLM routing test — if the keyword router stops
// hitting these, reviewers won't see the corresponding requirement
// demonstrated.
func TestDemoClient_KeywordRouting(t *testing.T) {
	cases := []struct {
		name         string
		userText     string
		expectedTool string
	}{
		// FAQ — direct policy queries
		{"faq refund", "How long do refunds take?", "lookup_faq"},
		{"faq payments", "What payment methods do you accept?", "lookup_faq"},
		{"faq cancellation", "Can I cancel my flight?", "lookup_faq"},
		// FAQ — phrasings the original keyword router missed (regression fixes)
		{"faq policies", "Do policies vary by supplier?", "lookup_faq"},
		{"faq card charged", "When is my card charged?", "lookup_faq"},
		{"faq change booking", "How do I change my booking?", "lookup_faq"},
		{"faq airline schedule", "What if the airline changes my schedule?", "lookup_faq"},
		{"faq data used", "How is my data used?", "lookup_faq"},
		{"faq taxes", "Are taxes included?", "lookup_faq"},
		{"faq secure", "Is my payment secure?", "lookup_faq"},

		// Explicit travel-search intents
		{"escalation human", "I want to talk to a human", "escalate_to_human"},
		{"escalation person", "Can I speak to a real person?", "escalate_to_human"},
		{"flight search", "Flights from Madrid to Lisbon", "search_flights"},
		{"hotel search", "Hotels in Lisbon", "search_hotels"},
		{"weather", "What's the weather in Lisbon?", "geocode_destination"},
		{"exchange", "How much is 500 in USD?", "get_exchange_rate"},
		{"book a trip", "Book me a trip, name John Doe", "create_booking"},
		{"list bookings", "Show my bookings", "list_bookings"},
	}

	demo := llm.NewDemoClient()
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			req := llm.ChatRequest{
				Messages: []llm.Message{{
					Role: llm.RoleUser,
					Content: []llm.ContentBlock{{
						Type: llm.BlockText,
						Text: tc.userText,
					}},
				}},
			}
			stream, err := demo.StreamChat(context.Background(), req)
			if err != nil {
				t.Fatalf("StreamChat: %v", err)
			}
			var toolUse *llm.Event
			for ev := range stream {
				if ev.Type == llm.EventToolUse {
					ev := ev
					toolUse = &ev
				}
			}
			if toolUse == nil {
				t.Fatalf("expected a tool_use event for %q, got none", tc.userText)
			}
			if toolUse.ToolName != tc.expectedTool {
				t.Errorf("query %q: expected tool %q, got %q",
					tc.userText, tc.expectedTool, toolUse.ToolName)
			}
		})
	}
}

// TestDemoClient_FinalReplyAfterToolResult drives the second turn of a
// tool-call loop — given a user message containing a tool_result block from
// the previous turn, the demo client must produce a text reply that quotes
// or summarises the tool result.
func TestDemoClient_FinalReplyAfterToolResult(t *testing.T) {
	// Simulate a turn where lookup_faq has already run and returned a result.
	faqResult, _ := json.Marshal(map[string]any{
		"matched": true,
		"results": []map[string]any{{
			"section":  "Refunds",
			"question": "How long do refunds take?",
			"answer":   "Card refunds 5–10 business days.",
			"score":    0.9,
		}},
	})

	req := llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: []llm.ContentBlock{
				{Type: llm.BlockText, Text: "How long do refunds take?"},
			}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
				{Type: llm.BlockToolUse, ToolUseID: "tu1", ToolName: "lookup_faq",
					ToolInput: json.RawMessage(`{"query":"refund timing"}`)},
			}},
			{Role: llm.RoleUser, Content: []llm.ContentBlock{
				{Type: llm.BlockToolResult, ToolResultID: "tu1", ToolResultContent: string(faqResult)},
			}},
		},
	}

	demo := llm.NewDemoClient()
	stream, err := demo.StreamChat(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	var text strings.Builder
	for ev := range stream {
		if ev.Type == llm.EventTextDelta {
			text.WriteString(ev.TextDelta)
		}
	}
	got := text.String()
	if !strings.Contains(got, "5–10 business days") {
		t.Errorf("expected reply to quote the answer verbatim, got: %q", got)
	}
	if strings.Contains(got, "Per our") {
		t.Errorf("expected reply to be the bare answer, not prefixed with 'Per our …'; got: %q", got)
	}
}

// TestDemoClient_EscalationReply asserts that an escalate_to_human tool
// result produces a handoff message in the final text.
func TestDemoClient_EscalationReply(t *testing.T) {
	escResult, _ := json.Marshal(map[string]any{
		"status": "escalated",
		"reason": "user requested human agent",
	})

	req := llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: []llm.ContentBlock{
				{Type: llm.BlockToolResult, ToolResultID: "tu", ToolResultContent: string(escResult)},
			}},
		},
	}

	demo := llm.NewDemoClient()
	stream, err := demo.StreamChat(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	var text strings.Builder
	for ev := range stream {
		if ev.Type == llm.EventTextDelta {
			text.WriteString(ev.TextDelta)
		}
	}
	got := text.String()
	if !strings.Contains(got, "escalated") && !strings.Contains(got, "human travel agent") {
		t.Errorf("expected handoff message, got: %q", got)
	}
}
