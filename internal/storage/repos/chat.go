// Package repos exposes thin data-access types for the application's tables.
// Each repo takes a *sql.DB and is safe for concurrent use.
package repos

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/xm/travel-assistant/internal/domain"
)

// ChatRepo persists chat sessions and their structured message history.
type ChatRepo struct {
	db *sql.DB
}

func NewChatRepo(db *sql.DB) *ChatRepo { return &ChatRepo{db: db} }

func (r *ChatRepo) CreateSession(ctx context.Context, s *domain.ChatSession) error {
	now := time.Now().UTC().Format(time.RFC3339)
	s.CreatedAt = parseTime(now)
	s.UpdatedAt = s.CreatedAt
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO chat_sessions (id, customer_name, escalated, summary, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		s.ID, nullableString(s.CustomerName), boolToInt(s.Escalated), nullableString(s.Summary), now, now,
	)
	return err
}

func (r *ChatRepo) GetSession(ctx context.Context, id string) (*domain.ChatSession, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(customer_name,''), escalated, COALESCE(summary,''), created_at, updated_at
		FROM chat_sessions WHERE id = ?`, id)
	var s domain.ChatSession
	var esc int
	var createdAt, updatedAt string
	if err := row.Scan(&s.ID, &s.CustomerName, &esc, &s.Summary, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	s.Escalated = esc != 0
	s.CreatedAt = parseTime(createdAt)
	s.UpdatedAt = parseTime(updatedAt)
	return &s, nil
}

// MarkEscalated flips the session's escalated flag. Idempotent.
func (r *ChatRepo) MarkEscalated(ctx context.Context, sessionID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE chat_sessions SET escalated = 1, updated_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), sessionID)
	return err
}

func (r *ChatRepo) SetSummary(ctx context.Context, sessionID, summary string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE chat_sessions SET summary = ?, updated_at = ? WHERE id = ?`,
		summary, time.Now().UTC().Format(time.RFC3339), sessionID)
	return err
}

// AppendMessage stores one assistant/user/system message. content_json is the
// raw JSON of the structured content (text + tool_use + tool_result blocks).
func (r *ChatRepo) AppendMessage(ctx context.Context, sessionID string, role domain.Role, contentJSON []byte) error {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var nextTurn int
	row := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(turn), 0) + 1 FROM chat_messages WHERE session_id = ?`, sessionID)
	if err := row.Scan(&nextTurn); err != nil {
		return fmt.Errorf("compute next turn: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO chat_messages (session_id, turn, role, content_json, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		sessionID, nextTurn, string(role), string(contentJSON), now,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chat_sessions SET updated_at = ? WHERE id = ?`, now, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListMessages returns all messages for a session ordered by turn ascending.
func (r *ChatRepo) ListMessages(ctx context.Context, sessionID string) ([]domain.Message, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, session_id, turn, role, content_json, created_at
		FROM chat_messages WHERE session_id = ? ORDER BY turn ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		var contentJSON, createdAt string
		var role string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Turn, &role, &contentJSON, &createdAt); err != nil {
			return nil, err
		}
		m.Role = domain.Role(role)
		m.ContentJSON = []byte(contentJSON)
		m.CreatedAt = parseTime(createdAt)
		out = append(out, m)
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
