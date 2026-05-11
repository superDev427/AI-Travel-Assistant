CREATE TABLE IF NOT EXISTS chat_sessions (
    id            TEXT PRIMARY KEY,
    customer_name TEXT,
    escalated     INTEGER NOT NULL DEFAULT 0,
    summary       TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS chat_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id   TEXT NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
    turn         INTEGER NOT NULL,
    role         TEXT NOT NULL,
    content_json TEXT NOT NULL,
    created_at   TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_session
    ON chat_messages(session_id, id);

CREATE TABLE IF NOT EXISTS bookings (
    id                          TEXT PRIMARY KEY,
    customer_name               TEXT NOT NULL,
    start_date                  TEXT NOT NULL,
    end_date                    TEXT NOT NULL,
    destination                 TEXT NOT NULL,
    flight_number               TEXT NOT NULL,
    hotel_name                  TEXT NOT NULL,
    supplier_confirmation_mock  TEXT NOT NULL,
    created_at                  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bookings_customer
    ON bookings(customer_name);

CREATE TABLE IF NOT EXISTS faq_chunks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    section     TEXT NOT NULL,
    question    TEXT NOT NULL,
    answer      TEXT NOT NULL,
    hash        TEXT NOT NULL UNIQUE,
    tokens_json TEXT NOT NULL
);
