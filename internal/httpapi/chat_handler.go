package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xm/travel-assistant/internal/agent"
	"github.com/xm/travel-assistant/internal/domain"
)

type chatRequest struct {
	SessionID    string `json:"session_id"`
	CustomerName string `json:"customer_name"`
	Message      string `json:"message"`
}

// handleChat is the SSE endpoint that drives the agent for one user turn.
//
// Flow:
//   1. Decode the request.
//   2. Resolve or create the chat session.
//   3. If the session is already escalated, short-circuit with a handoff
//      message (no LLM call).
//   4. Otherwise, kick off agent.Run() and forward each event as SSE.
func handleChat(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		req.Message = strings.TrimSpace(req.Message)
		if req.Message == "" {
			http.Error(w, "message is required", http.StatusBadRequest)
			return
		}

		// Resolve / create session.
		ctx := r.Context()
		session, err := resolveSession(ctx, d, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		sse := NewSSEWriter(w)
		if sse == nil {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		// Always send the session event first so the client can persist the
		// id for follow-ups.
		_ = sse.Send("session", map[string]string{"session_id": session.ID})

		// 3. If escalated, return a fixed handoff and bypass the agent.
		if session.Escalated {
			_ = sse.Send("delta", map[string]string{
				"text": "Your case is currently with a human travel agent — they will follow up shortly. " +
					"For urgent issues within 48 hours of travel, contact support directly.",
			})
			_ = sse.Send("done", map[string]any{})
			return
		}

		// 4. Run the agent and forward events.
		// Use a detached context with a generous timeout so the SSE doesn't
		// die when the client briefly stalls.
		runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()

		events := d.Agent.Run(runCtx, session.ID, req.Message)
		for ev := range events {
			if err := forwardAgentEvent(sse, ev); err != nil {
				return
			}
		}
	}
}

func forwardAgentEvent(sse *SSEWriter, ev agent.Event) error {
	switch ev.Type {
	case agent.EventDelta:
		return sse.Send("delta", map[string]string{"text": ev.Text})
	case agent.EventTool:
		return sse.Send("tool", map[string]string{
			"name":   ev.ToolName,
			"status": ev.ToolStatus,
		})
	case agent.EventEscalated:
		return sse.Send("escalated", map[string]string{"reason": ev.EscalationReason})
	case agent.EventDone:
		return sse.Send("done", map[string]any{})
	case agent.EventError:
		msg := "internal error"
		if ev.Err != nil {
			msg = humanizeError(ev.Err.Error())
		}
		return sse.Send("error", map[string]string{"message": msg})
	}
	return nil
}

func resolveSession(ctx context.Context, d Deps, req chatRequest) (*domain.ChatSession, error) {
	if req.SessionID != "" {
		s, err := d.ChatRepo.GetSession(ctx, req.SessionID)
		if err != nil {
			return nil, err
		}
		if s != nil {
			return s, nil
		}
		// Unknown ID — fall through and create with that id (idempotent UX).
	}
	s := &domain.ChatSession{
		ID:           sessionID(req.SessionID),
		CustomerName: req.CustomerName,
	}
	if err := d.ChatRepo.CreateSession(ctx, s); err != nil {
		return nil, err
	}
	return s, nil
}

func sessionID(provided string) string {
	if provided != "" {
		return provided
	}
	return "sess_" + uuid.NewString()
}

// humanizeError converts raw SDK / provider error strings into a friendlier
// message for the chat UI. The raw text is still logged server-side via the
// access-log middleware — only the user-visible string is replaced.
func humanizeError(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "401") && strings.Contains(lower, "anthropic"),
		strings.Contains(lower, "invalid x-api-key"),
		strings.Contains(lower, "authentication_error"):
		return "The server's Anthropic API key is invalid or missing. The operator must set a valid ANTHROPIC_API_KEY in .env and restart the server. See https://console.anthropic.com/settings/keys."
	case strings.Contains(lower, "429"), strings.Contains(lower, "rate_limit"):
		return "The Anthropic API is rate-limiting requests. Please wait a moment and try again."
	case strings.Contains(lower, "overloaded"):
		return "The Anthropic API is overloaded. Please retry in a few seconds."
	case strings.Contains(lower, "context deadline exceeded"), strings.Contains(lower, "timeout"):
		return "The request timed out. Please try a shorter question or retry."
	}
	return raw
}

var _ = errors.New
