package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/xm/travel-assistant/internal/llm"
)

// handleSessionMessages returns the chat transcript for a session so the
// minimal UI can repopulate after a refresh.
//
// Response: { "session_id": ..., "escalated": bool, "messages": [{role, text}] }
//
// Tool_use and tool_result blocks are dropped from the response — the UI
// shows only the human-visible text. Internally we still keep them in
// chat_messages for replay.
func handleSessionMessages(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		ctx := r.Context()

		session, err := d.ChatRepo.GetSession(ctx, id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if session == nil {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}

		raw, err := d.ChatRepo.ListMessages(ctx, id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		type uiMsg struct {
			Role string `json:"role"`
			Text string `json:"text"`
		}
		out := make([]uiMsg, 0, len(raw))
		for _, m := range raw {
			var blocks []llm.ContentBlock
			if err := json.Unmarshal(m.ContentJSON, &blocks); err != nil {
				continue
			}
			var text string
			for _, b := range blocks {
				if b.Type == llm.BlockText {
					text += b.Text
				}
			}
			if text == "" {
				continue
			}
			out = append(out, uiMsg{Role: string(m.Role), Text: text})
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session_id": session.ID,
			"escalated":  session.Escalated,
			"messages":   out,
		})
	}
}
