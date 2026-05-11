package repos

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/xm/travel-assistant/internal/domain"
)

// FAQRepo persists FAQ chunks and serves BM25 retrieval.
//
// Implementation notes
//
// Tokenisation is the same at ingest and query time so terms align:
//   1. Lowercase, strip punctuation, split on non-alphanumeric.
//   2. Drop short English stopwords.
//   3. Light stem (trim plurals and a few common suffixes).
//
// To favour queries that mirror the question phrasing, question tokens are
// appended twice and answer tokens once at ingest. Standard BM25 (k1=1.5,
// b=0.75) then runs over the expanded token list — a clean way to express the
// "question boost" without floating-point TF arithmetic.
//
// `score` returned to callers is BM25 / (BM25 + scoreSaturation), squashing the
// unbounded BM25 value into [0,1) so the model has a comparable confidence
// signal across queries. matchedThreshold is the absolute BM25 floor below
// which we tell the model "no good match" — this is what triggers the
// abstain-and-escalate behaviour required by the FAQ-faithfulness rule.
const (
	bm25K1 = 1.5
	// b is lower than the textbook 0.75. The FAQ corpus is small and chunks
	// vary in length; with b=0.75 longer Q/A pairs were unfairly penalised
	// (Pricing & Commission has a longer answer than Refunds, the two share
	// most query terms for "what's the service fee", and Refunds was winning
	// purely on length-normalisation). b=0.25 retains some length
	// normalisation without that bias.
	bm25B           = 0.25
	scoreSaturation = 6.0
	// matchedThreshold weeds out incidental matches. Combined with the
	// coverage multiplier (see Search), this penalises single-token hits
	// like "flight" alone in "can I bring my pet rabbit on the flight".
	matchedThreshold  = 2.5
	maxResultsDefault = 3
)

type FAQRepo struct {
	db *sql.DB
}

func NewFAQRepo(db *sql.DB) *FAQRepo { return &FAQRepo{db: db} }

// UpsertChunk inserts a chunk if no row exists with the same hash; otherwise
// updates the existing row. Hash is computed from section+question+answer so
// rewording the corpus re-ingests.
func (r *FAQRepo) UpsertChunk(ctx context.Context, section, question, answer string) error {
	tokens := tokenizeChunk(question, answer)
	tokensJSON, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	hash := chunkHash(section, question, answer)

	_, err = r.db.ExecContext(ctx, `
		INSERT INTO faq_chunks (section, question, answer, hash, tokens_json)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET
			section = excluded.section,
			question = excluded.question,
			answer = excluded.answer,
			tokens_json = excluded.tokens_json`,
		section, question, answer, hash, string(tokensJSON),
	)
	return err
}

// Count returns the number of chunks in the corpus. Used by ingest to decide
// whether to skip work.
func (r *FAQRepo) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM faq_chunks`).Scan(&n)
	return n, err
}

// Search runs BM25 retrieval over the corpus. Returns the top-k results
// (default 3) and a `matched` flag — false when the best raw BM25 score is
// below matchedThreshold.
func (r *FAQRepo) Search(ctx context.Context, query string, k int) (matched bool, results []domain.FAQResult, err error) {
	if k <= 0 {
		k = maxResultsDefault
	}
	qTokens := tokenizeQuery(query)
	if len(qTokens) == 0 {
		return false, nil, nil
	}

	chunks, err := r.loadAll(ctx)
	if err != nil {
		return false, nil, err
	}
	if len(chunks) == 0 {
		return false, nil, nil
	}

	// Corpus statistics.
	docFreq := make(map[string]int, 64)
	totalLen := 0
	for _, c := range chunks {
		seen := make(map[string]struct{}, len(c.Tokens))
		for _, t := range c.Tokens {
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			docFreq[t]++
		}
		totalLen += len(c.Tokens)
	}
	N := float64(len(chunks))
	avgDocLen := float64(totalLen) / N

	// Distinct query tokens for the coverage multiplier (see below). Use a
	// set so duplicate / synonym-expanded tokens don't inflate the denominator.
	distinctQuery := make(map[string]struct{}, len(qTokens))
	for _, qt := range qTokens {
		distinctQuery[qt] = struct{}{}
	}
	totalDistinct := float64(len(distinctQuery))

	type scored struct {
		chunk domain.FAQChunk
		raw   float64
	}
	all := make([]scored, 0, len(chunks))
	for _, c := range chunks {
		// term frequencies for this chunk
		tf := make(map[string]int, len(c.Tokens))
		for _, t := range c.Tokens {
			tf[t]++
		}
		docLen := float64(len(c.Tokens))

		var (
			score      float64
			matchedSet = make(map[string]struct{}, len(qTokens))
		)
		for _, qt := range qTokens {
			f, ok := tf[qt]
			if !ok {
				continue
			}
			matchedSet[qt] = struct{}{}
			df := docFreq[qt]
			idf := math.Log(1 + (N-float64(df)+0.5)/(float64(df)+0.5))
			tfPart := float64(f) * (bm25K1 + 1) /
				(float64(f) + bm25K1*(1-bm25B+bm25B*(docLen/avgDocLen)))
			score += idf * tfPart
		}

		// Coverage multiplier: penalise chunks where only a fraction of the
		// query's distinct tokens matched. The 0.3 exponent is intentionally
		// soft — a 1-of-2 match still keeps ~81% of its raw score (so short,
		// pointed queries like "do I need a visa" still match), while a
		// 1-of-4 match drops to ~66% (enough to push "pet rabbit on the
		// flight" below the matched threshold).
		// Coverage multiplier: penalise chunks where only a fraction of the
		// query's distinct tokens matched. We use min(1, 2*matched/total):
		// half-match-or-better keeps full score (so short queries like "do
		// I need a visa" still match on visa alone), but 1/4 or 1/3 matches
		// fall sharply (enough to push "pet rabbit on the flight" — only
		// "flight" hits — below the matched threshold).
		if totalDistinct > 0 {
			cov := 2 * float64(len(matchedSet)) / totalDistinct
			if cov > 1 {
				cov = 1
			}
			score *= cov
		}

		all = append(all, scored{chunk: c, raw: score})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].raw > all[j].raw })

	best := all[0].raw
	if best < matchedThreshold {
		return false, nil, nil
	}

	limit := k
	if limit > len(all) {
		limit = len(all)
	}
	results = make([]domain.FAQResult, 0, limit)
	for i := 0; i < limit; i++ {
		s := all[i]
		if s.raw <= 0 {
			break
		}
		results = append(results, domain.FAQResult{
			Section:  s.chunk.Section,
			Question: s.chunk.Question,
			Answer:   s.chunk.Answer,
			Score:    s.raw / (s.raw + scoreSaturation),
		})
	}
	return true, results, nil
}

// DebugScore is one row of SearchDebug's output.
type DebugScore struct {
	Label string
	Raw   float64
}

// SearchDebug returns every chunk's raw BM25 score for the given query, sorted
// descending. Used by tests only.
func (r *FAQRepo) SearchDebug(ctx context.Context, query string) (bestRaw float64, all []DebugScore, err error) {
	qTokens := tokenizeQuery(query)
	if len(qTokens) == 0 {
		return 0, nil, nil
	}
	chunks, err := r.loadAll(ctx)
	if err != nil {
		return 0, nil, err
	}
	if len(chunks) == 0 {
		return 0, nil, nil
	}
	docFreq := make(map[string]int, 64)
	totalLen := 0
	for _, c := range chunks {
		seen := make(map[string]struct{}, len(c.Tokens))
		for _, t := range c.Tokens {
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			docFreq[t]++
		}
		totalLen += len(c.Tokens)
	}
	N := float64(len(chunks))
	avgDocLen := float64(totalLen) / N

	distinctQuery := make(map[string]struct{}, len(qTokens))
	for _, qt := range qTokens {
		distinctQuery[qt] = struct{}{}
	}
	totalDistinct := float64(len(distinctQuery))

	all = make([]DebugScore, 0, len(chunks))
	for _, c := range chunks {
		tf := make(map[string]int, len(c.Tokens))
		for _, t := range c.Tokens {
			tf[t]++
		}
		docLen := float64(len(c.Tokens))
		var score float64
		matchedSet := make(map[string]struct{}, len(qTokens))
		for _, qt := range qTokens {
			f, ok := tf[qt]
			if !ok {
				continue
			}
			matchedSet[qt] = struct{}{}
			df := docFreq[qt]
			idf := math.Log(1 + (N-float64(df)+0.5)/(float64(df)+0.5))
			tfPart := float64(f) * (bm25K1 + 1) /
				(float64(f) + bm25K1*(1-bm25B+bm25B*(docLen/avgDocLen)))
			score += idf * tfPart
		}
		// Coverage multiplier: penalise chunks where only a fraction of the
		// query's distinct tokens matched. We use min(1, 2*matched/total):
		// half-match-or-better keeps full score (so short queries like "do
		// I need a visa" still match on visa alone), but 1/4 or 1/3 matches
		// fall sharply (enough to push "pet rabbit on the flight" — only
		// "flight" hits — below the matched threshold).
		if totalDistinct > 0 {
			cov := 2 * float64(len(matchedSet)) / totalDistinct
			if cov > 1 {
				cov = 1
			}
			score *= cov
		}
		all = append(all, DebugScore{
			Label: c.Section + " | " + c.Question + fmt.Sprintf(" (docLen=%d matched=%d/%d)", int(docLen), len(matchedSet), int(totalDistinct)),
			Raw:   score,
		})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Raw > all[j].Raw })
	if len(all) > 0 {
		bestRaw = all[0].Raw
	}
	return bestRaw, all, nil
}

func (r *FAQRepo) loadAll(ctx context.Context) ([]domain.FAQChunk, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, section, question, answer, hash, tokens_json FROM faq_chunks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.FAQChunk
	for rows.Next() {
		var c domain.FAQChunk
		var tokensJSON string
		if err := rows.Scan(&c.ID, &c.Section, &c.Question, &c.Answer, &c.Hash, &tokensJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(tokensJSON), &c.Tokens); err != nil {
			return nil, fmt.Errorf("unmarshal tokens for chunk %d: %w", c.ID, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 && errors.Is(rows.Err(), sql.ErrNoRows) {
		return nil, nil
	}
	return out, nil
}

// --- tokenisation -----------------------------------------------------------

var tokenSplit = regexp.MustCompile(`[^a-z0-9]+`)

// stopwords kept short: only words that carry no retrieval signal for our FAQ.
// Personal pronouns like "my" are stopwords because they appear in many FAQ
// questions ("Can I cancel **my** flight?") and matching on them inflates
// scores without adding meaning.
var stopwords = map[string]struct{}{
	"a": {}, "an": {}, "the": {}, "and": {}, "or": {}, "but": {}, "of": {},
	"in": {}, "on": {}, "at": {}, "to": {}, "for": {}, "from": {}, "by": {},
	"with": {}, "is": {}, "are": {}, "was": {}, "were": {}, "be": {}, "been": {},
	"being": {}, "do": {}, "does": {}, "did": {}, "doing": {}, "have": {},
	"has": {}, "had": {}, "having": {}, "i": {}, "me": {}, "my": {}, "mine": {},
	"myself": {}, "you": {}, "your": {}, "yours": {}, "yourself": {},
	"we": {}, "our": {}, "us": {}, "ours": {}, "ourselves": {},
	"it": {}, "its": {}, "itself": {}, "they": {}, "them": {}, "their": {},
	"theirs": {}, "themselves": {}, "this": {}, "that": {}, "these": {},
	"those": {}, "if": {}, "then": {}, "as": {}, "so": {}, "than": {},
	"too": {}, "very": {}, "can": {}, "will": {}, "would": {}, "should": {},
	"could": {}, "may": {}, "might": {}, "shall": {}, "about": {}, "into": {},
	"out": {}, "over": {}, "any": {}, "all": {}, "no": {}, "not": {},
	"what": {}, "which": {}, "who": {}, "whom": {}, "when": {}, "where": {},
	"why": {}, "how": {},
}

func tokenize(s string) []string {
	s = strings.ToLower(s)
	parts := tokenSplit.Split(s, -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) < 2 { // drops "" and stray single-character splits like the s in "what's"
			continue
		}
		if _, isStop := stopwords[p]; isStop {
			continue
		}
		out = append(out, stem(p))
	}
	return out
}

// querySynonyms expands a query token into one or more alternatives that
// appear in the FAQ corpus. Expansion runs **only at query time** so the
// chunk index stays clean — when "amex" appears in a query we also search for
// "american" and "express", which is how the corpus phrases it.
//
// Keys are post-stem forms (e.g. "card", not "cards").
var querySynonyms = map[string][]string{
	"amex":    {"american", "express"},
	"person":  {"human", "agent"},
	"human":   {"person", "agent"},
	"people":  {"human", "person"},
	"talk":    {"speak", "escalate", "contact"},
	"speak":   {"talk", "escalate", "contact"},
	"switch":  {"change"},
	"swap":    {"change"},
	"modify":  {"change"},
	"reach":   {"contact", "escalate"},
	"hotel":   {"booking"},
	"safe":    {"secure"},
	"info":    {"information"},
	"credit":  {"card"},
}

// queryPhraseRewrites expands multi-word phrases the user is likely to say
// but that aren't a literal substring of any FAQ. Applied before tokenisation.
var queryPhraseRewrites = []struct{ from, to string }{
	{"money back", "money back refund"},
	{"my money", "refund"},
	{"talk to a person", "escalate human agent"},
	{"talk to a human", "escalate human agent"},
	{"talk to someone", "escalate human agent"},
	{"speak to a person", "escalate human agent"},
	{"speak to a human", "escalate human agent"},
	{"speak to someone", "escalate human agent"},
	{"talk to a real", "escalate human agent"},
	{"real person", "human agent"},
	{"get a refund", "refund"},
	{"pay with", "payment method"},
}

// tokenizeQuery tokenises a search string with synonym expansion.
func tokenizeQuery(s string) []string {
	lower := strings.ToLower(s)
	for _, r := range queryPhraseRewrites {
		if strings.Contains(lower, r.from) {
			lower = strings.ReplaceAll(lower, r.from, r.to)
		}
	}
	base := tokenize(lower)
	seen := make(map[string]struct{}, len(base)*2)
	out := make([]string, 0, len(base)*2)
	add := func(t string) {
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	for _, t := range base {
		add(t)
		if syns, ok := querySynonyms[t]; ok {
			for _, s := range syns {
				add(stem(s))
			}
		}
	}
	return out
}

// stem applies a tiny suffix trimmer. Rules are applied in order: plural
// stripping first, then verb-ending strip. The chained approach matters for
// words like "bookings" — the -s rule alone leaves "booking", and a separate
// -ing pass then reduces it to "book" so query "book" matches.
//
// Conservative on purpose: more aggressive stemming would conflate distinct
// FAQ terms on this small corpus.
func stem(w string) string {
	// Plural -s (but not -ss as in "address").
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		w = w[:len(w)-1]
	}
	// Verb endings.
	switch {
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		return w[:len(w)-3]
	case len(w) > 5 && strings.HasSuffix(w, "ed"):
		return w[:len(w)-2]
	}
	return w
}

// tokenizeChunk weights question tokens 2× relative to answer tokens by
// appending the question tokens twice and answer tokens once. Standard BM25
// then naturally weights matches against the question more heavily.
func tokenizeChunk(question, answer string) []string {
	qt := tokenize(question)
	at := tokenize(answer)
	out := make([]string, 0, 2*len(qt)+len(at))
	out = append(out, qt...)
	out = append(out, qt...)
	out = append(out, at...)
	return out
}

func chunkHash(section, question, answer string) string {
	h := sha256.New()
	h.Write([]byte(section))
	h.Write([]byte{0})
	h.Write([]byte(question))
	h.Write([]byte{0})
	h.Write([]byte(answer))
	return hex.EncodeToString(h.Sum(nil))
}
