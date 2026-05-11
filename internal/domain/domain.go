// Package domain contains the core types shared across the application.
// These types do not depend on any other internal package.
package domain

import "time"

// Role is the author of a chat message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
)

// ChatSession represents a single user conversation.
type ChatSession struct {
	ID           string
	CustomerName string
	Escalated    bool
	Summary      string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Message is one turn in a conversation. ContentJSON preserves the structured
// content (text + tool_use + tool_result blocks) so the LLM call can be replayed
// faithfully on the next turn.
type Message struct {
	ID          int64
	SessionID   string
	Turn        int
	Role        Role
	ContentJSON []byte
	CreatedAt   time.Time
}

// Booking is the agency's record of a confirmed trip. The five "must-have"
// fields required by the assignment plus a synthetic supplier confirmation
// stand in for the (mocked) external booking call.
//
// JSON tags use snake_case so the HTTP /bookings endpoint and tool_result
// payloads expose a conventional REST-style shape. The DemoClient and any
// future consumers can rely on these names.
type Booking struct {
	ID                       string    `json:"id"`
	CustomerName             string    `json:"customer_name"`
	StartDate                string    `json:"start_date"` // ISO date YYYY-MM-DD
	EndDate                  string    `json:"end_date"`
	Destination              string    `json:"destination"`
	FlightNumber             string    `json:"flight_number"`
	HotelName                string    `json:"hotel_name"`
	SupplierConfirmationMock string    `json:"supplier_confirmation_mock"`
	CreatedAt                time.Time `json:"created_at"`
}

// FAQChunk is one Q/A entry retrieved from the curated corpus.
type FAQChunk struct {
	ID       int64
	Section  string
	Question string
	Answer   string
	Hash     string
	Tokens   []string // pre-tokenised lowercase terms; used by the BM25 retriever
}

// FAQResult is what the lookup_faq tool returns to the model. Score is in [0,1].
type FAQResult struct {
	Section  string  `json:"section"`
	Question string  `json:"question"`
	Answer   string  `json:"answer"`
	Score    float64 `json:"score"`
}
