package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// DemoClient is a scripted Client used when no Anthropic API key is available.
// It implements the same Client interface as the real Anthropic-backed client
// (so the rest of the agent loop is unchanged) but generates responses by
// keyword-matching the latest user message and emitting an appropriate
// tool_use event.
//
// Demo behaviour is INTENTIONALLY simple — keyword routing, no NLP. The point
// is to let a reviewer exercise the UI, SSE streaming, every tool, the
// booking-persistence flow, and the escalation flow without paying for or
// holding an Anthropic API key. For a real assignment review, the operator
// should still provide a real key.
//
// The state machine per turn:
//
//   1. Latest user-role message has no tool_result blocks → first call of a
//      new turn. Pick a tool based on keywords and emit one tool_use event.
//   2. Latest user-role message contains tool_result blocks → the agent has
//      already executed the tool. Produce a final text reply summarising the
//      tool result.
type DemoClient struct{}

func NewDemoClient() *DemoClient { return &DemoClient{} }

func (d *DemoClient) StreamChat(ctx context.Context, req ChatRequest) (<-chan Event, error) {
	out := make(chan Event, 8)
	go func() {
		defer close(out)
		events := d.decide(req)
		for _, ev := range events {
			select {
			case <-ctx.Done():
				return
			case out <- ev:
			}
		}
	}()
	return out, nil
}

// decide inspects the conversation and returns the events to emit for the
// next assistant turn.
func (d *DemoClient) decide(req ChatRequest) []Event {
	// Find the most recent user message and inspect whether it contains
	// tool_result blocks (post-tool turn) or just text (new user turn).
	latestUser := lastUserMessage(req.Messages)
	if latestUser == nil {
		return textOnly("Hi! I'm running in demo mode (no Anthropic API key). " +
			"Ask me about agency policies, weather, flights, hotels, or say \"book me a trip\".")
	}

	toolResults := extractToolResults(latestUser)
	if len(toolResults) > 0 {
		return finalReplyFromToolResults(toolResults)
	}

	userText := concatText(latestUser)
	lower := strings.ToLower(userText)

	// Greeting / very-short input → show the discovery help. Everything else
	// gets routed to a tool. FAQ is the fallback (rather than the help text)
	// because the FAQ tool already handles the "I don't have this" path
	// gracefully and most user messages are either a policy question or an
	// active travel-search intent.
	if isGreeting(lower, userText) {
		return textOnly(demoIntro + "\n\n" + demoSuggestions)
	}

	tool, args := routeKeywords(lower, userText)
	switch tool {
	case "lookup_faq",
		"list_bookings",
		"escalate_to_human",
		"geocode_destination",
		"get_weather",
		"search_flights",
		"search_hotels",
		"get_exchange_rate",
		"create_booking":
		// Emit the tool call without any chit-chat preamble — the final
		// reply (built from the tool result) is the only user-facing text.
		return toolUse(tool, args, "")
	}

	// Unreachable — routeKeywords always returns a tool. Keep the help text
	// as a defensive last resort.
	return textOnly(demoIntro + "\n\n" + demoSuggestions)
}

// isGreeting returns true for messages that are obviously not a question or
// action request — bare greetings, single-word inputs, etc.
func isGreeting(lower, original string) bool {
	trim := strings.TrimSpace(lower)
	if trim == "" {
		return true
	}
	words := strings.Fields(trim)
	if len(words) <= 2 {
		switch words[0] {
		case "hi", "hello", "hey", "yo", "sup", "hola", "howdy":
			return true
		}
	}
	return false
}

// --- keyword routing -------------------------------------------------------

var (
	cityRe   = regexp.MustCompile(`(?i)(?:in|to|from|for|about) ([A-Z][a-zA-Z\-]+(?: [A-Z][a-zA-Z\-]+)?)`)
	amountRe = regexp.MustCompile(`\b(\d+(?:\.\d+)?)\b`)

	// Stricter intent regexes so we don't grab FAQ-style questions that
	// happen to mention "flight", "hotel", "booking", or "airline".
	showBookingsRe = regexp.MustCompile(`(?i)\b(show|list|see|view|check|display)\s+(me\s+)?my\s+(booking|trip|reservation)`)
	bookImperativeRe = regexp.MustCompile(`(?i)\b(book\s+(it|this|me|us|the\s+trip|the\s+flight)|create\s+a?\s*booking|confirm\s+(the\s+)?booking)\b`)
	weatherActiveRe = regexp.MustCompile(`(?i)\b(weather|forecast|temperature|climate)\s+(in|for|at|on|near|around)\b|\b(weather|forecast)\s+like\b`)
	flightActiveRe  = regexp.MustCompile(`(?i)\b(flights?|fly)\s+(from|to|between)\b|\bfind\s+(me\s+)?(a\s+)?flight\b|\bsearch\s+(for\s+)?flights?\b|\bcheap(est)?\s+flights?\b`)
	hotelActiveRe   = regexp.MustCompile(`(?i)\bhotels?\s+(in|near|for|around)\b|\bfind\s+(me\s+)?(a\s+)?hotel\b|\bsearch\s+(for\s+)?hotels?\b|\baccommodation\s+in\b`)
	exchangeRe      = regexp.MustCompile(`(?i)\b(convert|conversion|exchange\s+rate)\b|\bhow\s+much\s+is\b.*\b(usd|eur|gbp|jpy|dollars?|euros?|pounds?|yen)\b|\bin\s+(usd|eur|gbp|jpy|dollars?|euros?|pounds?)\b`)
)

// routeKeywords picks the most appropriate tool for the given user message.
//
// Routing strategy (order matters):
//
//  1. Explicit non-FAQ intents first — escalation, list-bookings, create-booking,
//     currency conversion, and active travel searches (flights/hotels/weather).
//     These use stricter regex patterns so policy questions like "How do I
//     change my booking?" or "What if the airline changes my schedule?" do
//     NOT fall into them.
//  2. **FAQ is the default fallback.** Any message that doesn't trigger one
//     of the explicit intents above is sent to lookup_faq — the FAQ tool
//     handles unknown topics gracefully by returning matched=false, which
//     the renderer turns into an "I don't have that info; offer escalation"
//     reply.
//
// Routing to FAQ as the default is what makes the demo answer realistic for
// any paraphrase of an FAQ Q/A — without it, only a small whitelist of
// keywords would match.
func routeKeywords(lower, original string) (string, map[string]any) {
	switch {
	case contains(lower, "escalat", "speak to a human", "talk to a human", "talk to a person",
		"speak to a person", "real person", "want a human", "human agent", "human travel agent",
		"i need a human", "give me a human"):
		return "escalate_to_human", map[string]any{
			"reason":  "user requested human agent",
			"summary": "User asked to be handed off in demo mode: " + truncate(original, 200),
		}

	case showBookingsRe.MatchString(lower):
		return "list_bookings", map[string]any{
			"customer_name": demoCustomer(original),
		}

	case bookImperativeRe.MatchString(lower):
		return "create_booking", demoBookingArgs(original)

	case exchangeRe.MatchString(lower):
		from, to, amount := parseFXIntent(lower)
		return "get_exchange_rate", map[string]any{
			"from":   from,
			"to":     to,
			"amount": amount,
		}

	case weatherActiveRe.MatchString(lower):
		// Two-step: geocode first; the weather call follows on the next turn.
		return "geocode_destination", map[string]any{
			"query": extractCity(original, "Lisbon"),
		}

	case flightActiveRe.MatchString(lower):
		origin, dest, date := parseFlightIntent(original)
		return "search_flights", map[string]any{
			"origin":         origin,
			"destination":    dest,
			"departure_date": date,
			"adults":         1,
		}

	case hotelActiveRe.MatchString(lower):
		return "search_hotels", map[string]any{
			"city_code": extractCityCode(original, "LIS"),
		}
	}

	// Default: send to the FAQ retriever. If the question isn't in the FAQ,
	// the tool returns matched=false and the demo renderer politely says so
	// and offers escalation — which is the right behaviour for "I don't know".
	return "lookup_faq", map[string]any{
		"query": original,
	}
}

// --- helpers reading the conversation --------------------------------------

func lastUserMessage(msgs []Message) *Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == RoleUser {
			m := msgs[i]
			return &m
		}
	}
	return nil
}

func concatText(m *Message) string {
	var b strings.Builder
	for _, blk := range m.Content {
		if blk.Type == BlockText {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(blk.Text)
		}
	}
	return b.String()
}

func extractToolResults(m *Message) []ContentBlock {
	var out []ContentBlock
	for _, blk := range m.Content {
		if blk.Type == BlockToolResult {
			out = append(out, blk)
		}
	}
	return out
}

// --- canned-reply generation -----------------------------------------------

const (
	demoIntro       = "(running in demo mode — no Anthropic API key configured)"
	demoSuggestions = `Try one of these:
• "How long do refunds take?"  — FAQ retrieval
• "Weather in Lisbon next week" — geocoding + weather
• "Flights from Madrid to Lisbon on 2026-06-12" — flight search
• "Hotels in Lisbon" — hotel search
• "How much is €500 in USD?" — exchange rate
• "Book me a trip, name John Doe" — create a booking
• "Show my bookings, name John Doe" — list bookings
• "I want to talk to a human" — escalation`
)

func textOnly(text string) []Event {
	return []Event{
		{Type: EventTextDelta, TextDelta: text},
		{Type: EventStop, StopReason: "end_turn"},
	}
}

func toolUse(name string, args map[string]any, preamble string) []Event {
	id := fmt.Sprintf("toolu_demo_%d", time.Now().UnixNano())
	input, err := json.Marshal(args)
	if err != nil {
		input = []byte("{}")
	}
	evs := make([]Event, 0, 3)
	if preamble != "" {
		evs = append(evs, Event{Type: EventTextDelta, TextDelta: preamble + "\n"})
	}
	evs = append(evs,
		Event{Type: EventToolUse, ToolUseID: id, ToolName: name, ToolInput: input},
		Event{Type: EventStop, StopReason: "tool_use"},
	)
	return evs
}

// finalReplyFromToolResults composes a single text reply from one or more
// tool_result blocks. The format depends on the tool that produced each
// result so the canned reply reads naturally.
func finalReplyFromToolResults(results []ContentBlock) []Event {
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(renderToolResult(r.ToolResultContent))
	}
	if b.Len() == 0 {
		b.WriteString("Done.")
	}
	return []Event{
		{Type: EventTextDelta, TextDelta: b.String()},
		{Type: EventStop, StopReason: "end_turn"},
	}
}

// renderToolResult unmarshals the structured tool result into a brief
// human-friendly paragraph. Falls back to the raw JSON if the shape isn't
// recognised.
func renderToolResult(raw string) string {
	var asMap map[string]any
	if err := json.Unmarshal([]byte(raw), &asMap); err != nil {
		return raw
	}
	// FAQ shape: {matched: bool, results: [{section, question, answer, score}]}
	if matched, ok := asMap["matched"].(bool); ok {
		if matched {
			results, _ := asMap["results"].([]any)
			if len(results) > 0 {
				if r0, ok := results[0].(map[string]any); ok {
					// Return the answer verbatim, with no "Per our X policy:"
					// prefix — the user wants just the answer.
					answer, _ := r0["answer"].(string)
					return answer
				}
			}
		}
		return "I don't have that specific information in our FAQ. " +
			"Would you like me to escalate this to a human travel agent?"
	}
	// Booking confirmation
	if status, ok := asMap["status"].(string); ok && status == "confirmed" {
		if b, ok := asMap["booking"].(map[string]any); ok {
			return fmt.Sprintf("Booked! Confirmation: %v. Your trip to %v runs %v → %v with flight %v and hotel %v.",
				b["supplier_confirmation_mock"], b["destination"],
				b["start_date"], b["end_date"], b["flight_number"], b["hotel_name"])
		}
		return "Your booking is confirmed."
	}
	// Escalation
	if status, ok := asMap["status"].(string); ok && status == "escalated" {
		return "Your case has been escalated. A human travel agent will follow up shortly. " +
			"For urgent issues within 48 hours of travel, contact support directly."
	}
	// Bookings list. JSON serialises an empty slice as `null` (not `[]`) when
	// the Go value is a nil slice — so we must accept BOTH the missing key
	// and a non-array value as "no bookings".
	if raw, exists := asMap["bookings"]; exists {
		bookings, _ := raw.([]any)
		if len(bookings) == 0 {
			return "I don't see any existing bookings on file. Want me to help you create one?"
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("You have %d booking(s):\n", len(bookings)))
		for i, b := range bookings {
			bm, _ := b.(map[string]any)
			fmt.Fprintf(&sb, "  %d. %v → %v (%v → %v, flight %v, %v)\n",
				i+1, bm["destination"], bm["hotel_name"],
				bm["start_date"], bm["end_date"], bm["flight_number"], bm["supplier_confirmation_mock"])
		}
		return sb.String()
	}
	// Flights
	if offers, ok := asMap["offers"].([]any); ok {
		if len(offers) == 0 {
			return "No flights matched (the Amadeus test API has limited routes; try different cities/dates)."
		}
		var sb strings.Builder
		sb.WriteString("Flight options:\n")
		for i, o := range offers {
			om, _ := o.(map[string]any)
			fmt.Fprintf(&sb, "  %d. %v (%v → %v) — %v %v\n",
				i+1, om["flight_number"], om["origin_code"], om["destination_code"],
				om["price_total"], om["price_currency"])
		}
		return sb.String()
	}
	// Hotels
	if hotels, ok := asMap["hotels"].([]any); ok {
		if len(hotels) == 0 {
			return "No hotels matched in that city (Amadeus test data is sparse)."
		}
		var sb strings.Builder
		sb.WriteString("Hotel options:\n")
		for i, h := range hotels {
			hm, _ := h.(map[string]any)
			fmt.Fprintf(&sb, "  %d. %v (city %v)\n", i+1, hm["name"], hm["city_code"])
		}
		return sb.String()
	}
	// Geocode
	if results, ok := asMap["results"].([]any); ok && len(results) > 0 {
		if r0, ok := results[0].(map[string]any); ok {
			name, _ := r0["name"].(string)
			country, _ := r0["country"].(string)
			return fmt.Sprintf("Found %s, %s. (In demo mode I won't auto-chain into weather — you can ask for the weather there next.)", name, country)
		}
	}
	// Weather
	if daily, ok := asMap["daily"].([]any); ok {
		if len(daily) == 0 {
			return "I couldn't get weather for that window (Open-Meteo only forecasts ~16 days ahead)."
		}
		var sb strings.Builder
		sb.WriteString("Weather forecast:\n")
		for i, d := range daily {
			if i >= 3 {
				break
			}
			dm, _ := d.(map[string]any)
			fmt.Fprintf(&sb, "  %v: %v°C–%v°C, %vmm rain\n",
				dm["date"], dm["temperature_min_c"], dm["temperature_max_c"], dm["precipitation_mm"])
		}
		return sb.String()
	}
	// Exchange rate
	if rate, ok := asMap["rate"].(float64); ok {
		from, _ := asMap["from"].(string)
		to, _ := asMap["to"].(string)
		amount, _ := asMap["amount"].(float64)
		result, _ := asMap["result"].(float64)
		return fmt.Sprintf("%g %s = %g %s (rate: %g).", amount, from, result, to, rate)
	}
	// Error envelope
	if errMsg, ok := asMap["error"].(string); ok {
		return "The tool returned an error: " + errMsg
	}
	return raw
}

// --- parsing helpers --------------------------------------------------------

func contains(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// demoCustomer pulls a customer name from "name X" or "I'm X". Falls back to
// "Demo Customer" so list_bookings never errors on missing field.
var nameRe = regexp.MustCompile(`(?i)(?:name(?: is)?|I am|I'm)\s+([A-Z][a-zA-Z]+(?:\s+[A-Z][a-zA-Z]+)?)`)

func demoCustomer(text string) string {
	m := nameRe.FindStringSubmatch(text)
	if len(m) > 1 {
		return m[1]
	}
	return "Demo Customer"
}

// demoBookingArgs builds a plausible create_booking input from the user
// message + sensible defaults so the demo doesn't require the user to type
// six fields in one message.
func demoBookingArgs(text string) map[string]any {
	dest := extractCity(text, "Lisbon")
	return map[string]any{
		"customer_name": demoCustomer(text),
		"start_date":    "2026-06-12",
		"end_date":      "2026-06-17",
		"destination":   dest,
		"flight_number": "IB3128",
		"hotel_name":    "Memmo Alfama",
	}
}

func extractCity(text, fallback string) string {
	m := cityRe.FindStringSubmatch(text)
	if len(m) > 1 {
		return m[1]
	}
	return fallback
}

var cityCodeMap = map[string]string{
	"lisbon":    "LIS",
	"madrid":    "MAD",
	"paris":     "PAR",
	"london":    "LON",
	"barcelona": "BCN",
	"berlin":    "BER",
	"rome":      "ROM",
	"amsterdam": "AMS",
	"new york":  "NYC",
	"tokyo":     "TYO",
}

func extractCityCode(text, fallback string) string {
	lower := strings.ToLower(text)
	for city, code := range cityCodeMap {
		if strings.Contains(lower, city) {
			return code
		}
	}
	return fallback
}

func parseFlightIntent(text string) (origin, dest, date string) {
	lower := strings.ToLower(text)
	origin, dest = "MAD", "LIS"
	// Crude origin→destination pattern: "from X to Y"
	if from := strings.Index(lower, "from "); from >= 0 {
		rest := text[from+5:]
		if to := strings.Index(strings.ToLower(rest), " to "); to >= 0 {
			origin = strings.TrimSpace(rest[:to])
			origin = extractCityCode(origin, origin)
			tail := rest[to+4:]
			endIdx := strings.IndexAny(tail, " ,.")
			if endIdx < 0 {
				endIdx = len(tail)
			}
			dest = strings.TrimSpace(tail[:endIdx])
			dest = extractCityCode(dest, dest)
		}
	}
	// ISO date pattern
	dateRe := regexp.MustCompile(`\b(20\d{2})-(\d{2})-(\d{2})\b`)
	if m := dateRe.FindStringSubmatch(text); len(m) > 0 {
		date = m[0]
	} else {
		// Default to ~3 months out so it stays within the forecast window
		// most of the year.
		date = time.Now().AddDate(0, 3, 0).Format("2006-01-02")
	}
	return strings.ToUpper(origin), strings.ToUpper(dest), date
}

func parseFXIntent(lower string) (from, to string, amount float64) {
	from, to, amount = "EUR", "USD", 1
	if strings.Contains(lower, "usd") || strings.Contains(lower, "dollar") {
		to = "USD"
		from = "EUR"
	}
	if strings.Contains(lower, "eur") || strings.Contains(lower, "euro") {
		// If the user asks about euros, they probably want USD→EUR
		if strings.Contains(lower, "to euro") || strings.Contains(lower, "in euro") {
			from = "USD"
			to = "EUR"
		}
	}
	if m := amountRe.FindStringSubmatch(lower); len(m) > 1 {
		if v, err := strconvParseFloat(m[1]); err == nil {
			amount = v
		}
	}
	return
}

// strconvParseFloat is wrapped to avoid an import for one call site.
func strconvParseFloat(s string) (float64, error) {
	var v float64
	_, err := fmt.Sscanf(s, "%f", &v)
	return v, err
}
