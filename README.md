# AI Travel Assistant

An AI travel assistant for an online travel agency. Customers can chat with it
to choose a destination, check weather and flight availability, search hotels,
convert currencies, get answers to agency FAQs (grounded in a curated PDF),
review their existing bookings, and book a new trip. The assistant escalates
to a human travel agent when the request is out of scope or the customer asks
for one.

Built for the XM AI Engineer take-home assignment.

---

## Overview

| Capability | How it works |
| --- | --- |
| Help the customer **choose a destination** | The agent elicits preferences (departure city, dates, budget, climate, interests) in one consolidated question, then validates 2–3 candidates with `get_weather` and `search_flights` **before** recommending. It never recommends a destination whose climate or route hasn't been verified by a tool call. |
| **Book a trip** | After confirming the six required fields verbatim with the customer, `create_booking` persists a row in the local SQLite database. The external supplier booking is **mocked** — the local row is the source of truth per the assignment. |
| **Weather** | [Open-Meteo](https://open-meteo.com) forecast + geocoding. No API key required. |
| **Flights & hotels** | [Amadeus Self-Service](https://developers.amadeus.com/) test environment. OAuth2 client-credentials with auto-refresh. |
| **Exchange rates** | [exchangerate.host](https://exchangerate.host) (free tier). |
| **Agency FAQs** | The provided FAQ PDF was converted by hand to chunked markdown (`internal/faq/data/faq.md`), ingested into SQLite at boot, retrieved at query time via BM25 over a tokenised + lightly-stemmed Q+A index, with a small synonym layer. The retriever returns an explicit `matched: false` for weak matches so the model abstains rather than fabricating. |
| **Stream responses** | Server-Sent Events. The agent forwards Anthropic stream deltas directly to the browser. |
| **Persist & retrieve chat history** | `chat_sessions` + `chat_messages` tables. Every turn is replayed on the next request, so multi-turn references work. `GET /sessions/{id}/messages` repopulates the UI after a refresh. |
| **Check existing bookings** | `list_bookings` tool + `GET /bookings?customer=…` HTTP endpoint. |
| **Escalation** | The `escalate_to_human` tool flags the session; subsequent turns on that session short-circuit to a handoff response (no further LLM calls). Triggers: explicit user request, out-of-scope topics (payments processing, refund approval, legal, medical), or `matched: false` from `lookup_faq` on insistent policy questions. |

---

## Architecture

```
Browser (HTML/JS, SSE, localStorage session_id)
        │
        ▼
HTTP server (chi)
  POST /chat (SSE)   GET /bookings   GET /sessions/{id}/messages   /health
        │
        ▼
   Agent loop  ◄──── ChatRepo (load+save history; truncate to last N)
        │
        ▼
   LLM client (Anthropic) ──── stream events + tool_use blocks
        │
        ▼
   Tool dispatcher ─────────────────────────────────────────────────┐
        │            │           │            │                      │
        ▼            ▼           ▼            ▼                      ▼
   weather   flights/hotels   exchange   lookup_faq (BM25)    bookings + escalate
   Open-Meteo  Amadeus        rate host  SQLite               SQLite (mocked supplier)
```

**Chat turn flow:** The browser POSTs `{session_id, message}` to `/chat`. The
handler resolves the session, then opens an SSE stream and calls the agent.
The agent loads the prior chat history, calls Claude with the registered
tools, and forwards `text_delta` events to the SSE writer as they arrive. When
Claude emits a `tool_use` block, the agent runs the tool locally and feeds the
`tool_result` back to Claude; this loops until `end_turn` (or the safety cap).
Every assistant turn and tool_result is persisted to `chat_messages` so the
next turn can replay the full conversation faithfully — including tool calls.

---

## Project Layout

```
cmd/server/main.go                  # entry point — wires config → deps → server
internal/
  config/                           # .env + environment loader
  domain/                           # shared types (ChatSession, Booking, FAQChunk, …)
  agent/
    agent.go                        # tool-calling loop + streaming bridge
    system_prompt.go                # full system prompt (anti-hallucination rules)
    agent_test.go                   # happy booking, escalation, faithfulness, history-replay
  llm/
    client.go                       # Client interface + ChatRequest / Event types
    anthropic.go                    # Anthropic SDK implementation w/ prompt caching
    fake.go                         # scripted FakeClient for tests
  tools/
    registry.go                     # name → handler dispatch
    weather.go flights.go hotels.go exchange.go faq.go bookings.go escalate.go
  providers/
    openmeteo/                      # geocoding + forecast
    amadeus/                        # OAuth2 token cache + flight + hotel search
    exchangerate/                   # currency conversion
    httpx/                          # shared retry/backoff transport
  storage/
    sqlite/db.go, migrations/001_init.sql
    repos/chat.go booking.go faq.go (BM25 retrieval lives here)
  faq/
    data/faq.md                     # canonical FAQ corpus (one Q/A per chunk)
    ingest.go                       # idempotent load on boot
  httpapi/
    server.go                       # chi router + middleware + embed UI
    chat_handler.go                 # POST /chat (SSE)
    sessions_handler.go             # GET /sessions/{id}/messages
    bookings_handler.go             # GET /bookings
    sse.go                          # SSE writer helper
    ui/index.html, ui/app.js        # served via embed.FS
  observability/                    # slog logger + access-log middleware
.env.example, Makefile, go.mod
```

---

## Setup & Run

### Prerequisites

- Go 1.22+
- `ANTHROPIC_API_KEY`
- Amadeus Self-Service test credentials (free at <https://developers.amadeus.com/>)
- exchangerate.host free-tier access key (optional — without it, FX requests fail gracefully)

### Steps

```sh
cp .env.example .env
# Fill in the keys in .env

make tidy         # download go modules
make run          # starts the server, runs migrations, ingests FAQ corpus
```

Open <http://localhost:8080> in a browser.

### Make targets

| Command | What it does |
| --- | --- |
| `make run` | Start the HTTP server. Runs migrations + FAQ ingest automatically. |
| `make test` | Run all unit + integration tests. **Works on a fresh checkout with no third-party keys** — all third-party APIs are mocked. |
| `make build` | Compile a single static binary into `./bin/server`. |
| `make tidy` | `go mod tidy`. |
| `make clean` | Delete `./bin` and `./data`. |

### Environment variables

| Variable | Required? | Default | Notes |
| --- | --- | --- | --- |
| `ANTHROPIC_API_KEY` | ✅ | — | Get one at <https://console.anthropic.com>. |
| `ANTHROPIC_MODEL` | — | `claude-sonnet-4-6` | Override to try another model. |
| `AMADEUS_CLIENT_ID` | — | — | Test API will return errors without it; UI will surface tool-error messages. |
| `AMADEUS_CLIENT_SECRET` | — | — | |
| `AMADEUS_BASE_URL` | — | `https://test.api.amadeus.com` | Production URL would be `https://api.amadeus.com`. |
| `OPENMETEO_BASE_URL` | — | `https://api.open-meteo.com` | No key required. |
| `OPENMETEO_GEOCODING_BASE_URL` | — | `https://geocoding-api.open-meteo.com` | No key required. |
| `EXCHANGERATE_BASE_URL` | — | `https://api.exchangerate.host` | |
| `EXCHANGERATE_ACCESS_KEY` | — | — | Required for the free tier. |
| `DB_PATH` | — | `./data/app.db` | SQLite file path. WAL mode. |
| `HTTP_ADDR` | — | `:8080` | Listen address. |
| `LOG_LEVEL` | — | `info` | `debug`/`info`/`warn`/`error`. JSON-structured via `log/slog`. |

To wipe state and start fresh: `rm -rf ./data` (or `make clean`).

---

## API Reference

### `POST /chat`

Request body:

```json
{
  "session_id": "sess_…",   // optional; omit to create a new session
  "customer_name": "Jane",  // optional; recorded on the session
  "message": "How long do refunds take?"
}
```

Response: `text/event-stream`. Events:

| `event` | `data` | When |
| --- | --- | --- |
| `session` | `{session_id}` | First event |
| `delta` | `{text}` | Each chunk of assistant text |
| `tool` | `{name, status}` | `status` is `running` then `ok` (or `error`) |
| `escalated` | `{reason}` | The session has been handed off to a human |
| `done` | `{}` | Assistant turn finished |
| `error` | `{message}` | Unrecoverable failure mid-turn |

### `GET /sessions/{id}/messages`

Returns the human-visible transcript of a session (tool blocks omitted). Used
by the UI to repopulate after a page refresh.

```json
{
  "session_id": "sess_…",
  "escalated": false,
  "messages": [
    {"role": "user", "text": "…"},
    {"role": "assistant", "text": "…"}
  ]
}
```

### `GET /bookings?customer=<name>`

Returns the bookings whose `customer_name` matches (case-insensitive). Used
by reviewers to verify the assignment's "booking record present in local DB"
requirement is satisfied.

### `GET /health`

Returns `{"status":"ok"}`. No auth.

---

## How to Extend

### Add a new tool

1. Drop a file in `internal/tools/`, e.g. `attractions.go`, exporting a
   `Register…Tool(r *Registry, p MyProvider)` function.
2. Define the tool's input schema as a `map[string]any` and a `Handle` closure
   that decodes the input, calls the provider, and returns a JSON string.
3. Wire it into `cmd/server/main.go` next to the existing `tools.Register…`
   calls.
4. Write a unit test under `internal/tools/` with a fake provider.

### Swap the LLM provider

Implement `llm.Client` (one method: `StreamChat`) in a new file. The agent
depends only on this interface — see `internal/llm/anthropic.go` for the
shape. Construct the new client in `cmd/server/main.go` instead of
`llm.NewAnthropicClient`.

### Swap SQLite for Postgres

Each repository in `internal/storage/repos/` exposes a small struct over
`*sql.DB`. To use Postgres, change the driver import in
`internal/storage/sqlite/db.go` (or write a new `pg` package) and adjust the
DSN. The repository code itself is standard `database/sql` and should port
with minor SQL-dialect tweaks (e.g. `INSERT … ON CONFLICT` syntax is already
SQLite-flavoured; Postgres equivalent is identical).

---

## Correctness Strategy

For every supported question type the assistant either (a) answers from a
**grounded tool result**, (b) **abstains** ("I don't have that information")
and offers escalation, or (c) **escalates** outright. The system prompt
enforces this rule by rule. Two test suites guard it:

- **`TestFAQ_GoldenQuestions`** (`internal/storage/repos/faq_test.go`) — a
  table of paraphrased FAQ queries and their expected source section. A
  retrieval regression (tokenization, BM25 parameters, corpus drift) makes
  this test fail before the model ever sees it.
- **`TestFAQ_NoMatch`** — queries with no answer in the FAQ must return
  `matched: false`, which is what triggers the model's abstain-and-escalate
  flow.
- **`TestFAQ_FaithfulnessLoop`** (`internal/agent/agent_test.go`) — drives
  the agent through a full turn against the real FAQ repo and asserts the
  verbatim policy phrase (e.g. "5–10 business days") ends up in the final
  streamed text. Catches model-level regressions, not just retrieval.
- **`TestEscalationFlow`**, **`TestHappyBookingPath`**, **`TestHistoryReplay`**
  cover the other end-to-end invariants the assignment cares about.

### How to add a new golden FAQ question

Open `internal/storage/repos/faq_test.go`, add a row to the `cases` table in
`TestFAQ_GoldenQuestions` with the paraphrased query and the expected
section. Run `make test`. If retrieval needs a new synonym to handle the
phrasing, add it to `querySynonyms` (or `queryPhraseRewrites` for multi-word)
in `internal/storage/repos/faq.go`.

---

## Verification (manual end-to-end)

1. `cp .env.example .env`, fill the keys, `make run`, open <http://localhost:8080>.
2. **FAQ correctness**:
   - "What payment methods do you accept?" → Visa/Mastercard/Amex/PayPal + bank transfer ≥7 days + no cash/crypto.
   - "How long do refunds take?" → 5–10 / 1–3 / 3–7 business days for card / PayPal / bank.
   - "Is there a fee to change my booking?" → €15 voluntary change fee + supplier change fee + fare diff.
   - "Can I bring my dog on the flight?" → assistant abstains and offers escalation.
3. **Destination help** ("choose a destination" requirement): "I want to go somewhere warm in October for a week, budget €1500, leaving from Berlin" — agent should call `get_weather` and `search_flights` for each candidate before recommending.
4. **Trip planning**: "5-day trip to Lisbon in mid-June from Madrid" — geocode → weather → flights, streaming live.
5. **Currency**: "show that in USD" — calls `get_exchange_rate`.
6. **Booking**: "Book it. Name John Doe, flight IB3128, hotel Memmo Alfama." — agent confirms fields then calls `create_booking`. `GET /bookings?customer=John%20Doe` returns the new row with all six fields.
7. **Recall**: "Show my bookings" — `list_bookings` tool returns the same row.
8. **Escalation**: "I want to talk to a human" — SSE `escalated` event fires; UI shows the handoff banner.
9. **Refresh page**: `session_id` persists in `localStorage`; `GET /sessions/{id}/messages` repopulates the transcript.
10. `make test` is green on a fresh checkout (no third-party keys needed — fakes + httptest).

---

## Observability

- Structured JSON access logs via `log/slog`, one line per HTTP request.
- Every log line includes a generated `request_id` (also stamped on the
  `X-Request-ID` response header) so a turn can be traced end-to-end.
- Tool errors are logged with the tool name and the input that triggered them
  (without the user message itself, to avoid logging PII).
- Set `LOG_LEVEL=debug` to see per-turn agent decisions (loaded history size,
  stop reason, tool dispatch outcomes).

---

## AI-Tooling Disclosure (required by the assignment)

This solution was authored by **{candidate name}**. Claude Code (Anthropic)
was used as a coding assistant for boilerplate: HTTP handlers, SQLite
migrations, provider client scaffolding from the API docs, integration-test
fixtures, and the chat UI.

The following were **designed and implemented by hand**, and the candidate
can explain every decision: the agent tool-calling loop and SSE streaming
bridge ([internal/agent/agent.go](internal/agent/agent.go)), the tool
registry pattern ([internal/tools/registry.go](internal/tools/registry.go)),
the system prompt and faithfulness rules
([internal/agent/system_prompt.go](internal/agent/system_prompt.go)), the
FAQ BM25 retriever — tokenisation, stemming, synonym expansion, coverage
multiplier, threshold tuning
([internal/storage/repos/faq.go](internal/storage/repos/faq.go)) — the
data model
([internal/storage/sqlite/migrations/001_init.sql](internal/storage/sqlite/migrations/001_init.sql)),
the LLM client abstraction
([internal/llm/](internal/llm/)), and the escalation flow.

This disclosure is required by the assignment to avoid rejection.

---

## Trade-offs & Out of Scope

What was **deliberately not built** for this take-home:

- **Real external bookings** — mocked at `create_booking`, per the
  assignment's instruction. The local DB row is the source of truth.
- **Payments** — explicitly out of scope.
- **Client authorization** — explicitly out of scope. The session ID lives
  in `localStorage` and is the only identifier; a production deployment
  would put OAuth/JWT in front.
- **Embeddings-based RAG over the FAQ** — the corpus is small (≈20 Q/As) and
  BM25 plus a small synonym layer hits the golden-question set reliably. An
  embeddings pipeline (Voyage, OpenAI, etc.) would scale to larger corpora
  but adds dependency surface; the FAQRepo's `Search` interface is
  swappable.
- **Rolling-summary history compaction** — the agent caps in-memory history
  at the most recent N messages (default 24). Long-running sessions are not
  exercised by the assignment; a summary fallback is straightforward to add
  if/when needed.
- **Production deployment** — no Dockerfile, no Kubernetes manifests, no
  CI config. The binary is a single static Go executable; deployment shape
  is left to the operator.
