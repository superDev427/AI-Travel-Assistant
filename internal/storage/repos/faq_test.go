package repos_test

import (
	"context"
	"strings"
	"testing"

	"github.com/xm/travel-assistant/internal/faq"
	"github.com/xm/travel-assistant/internal/storage/repos"
	"github.com/xm/travel-assistant/internal/storage/sqlite"
)

// TestFAQ_GoldenQuestions is the regression suite for FAQ retrieval. Each row
// is a paraphrased query and the section the top result must come from.
// Failing this test indicates a retrieval regression (tokenization, BM25
// parameters, corpus drift, etc.).
func TestFAQ_GoldenQuestions(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := repos.NewFAQRepo(db)
	n, err := faq.Ingest(ctx, repo)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if n == 0 {
		t.Fatal("expected at least one FAQ chunk to be ingested")
	}

	cases := []struct {
		name            string
		query           string
		expectedSection string
	}{
		{"refund timing", "how long until I get my money back for a cancelled card payment", "Refunds"},
		{"amex accepted", "do you take Amex", "Payments"},
		{"hotel changes", "I need to switch my hotel dates", "Cancellations & Changes"},
		{"card security", "is my credit card info safe", "Payments"},
		{"loyalty points", "can I get points on this booking", "Loyalty & Discounts"},
		{"service fee", "what's the service fee", "Pricing & Commission"},
		{"visa info", "do I need a visa", "Documentation & Visas"},
		{"human handoff", "I want to talk to a person", "Support & Escalation"},
		{"refund timing alt", "when will refund clear", "Refunds"},
		{"flight cancel", "can I cancel my flight", "Cancellations & Changes"},
		{"currency", "what currency do you charge in", "General"},
		{"insurance", "do you offer travel insurance", "Travel Insurance"},
		{"data usage", "how do you use my personal data", "Privacy & Security"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			matched, results, err := repo.Search(ctx, tc.query, 3)
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if !matched {
				t.Fatalf("expected matched=true; got matched=false for query %q", tc.query)
			}
			if len(results) == 0 {
				t.Fatalf("expected at least one result for %q", tc.query)
			}
			if !strings.EqualFold(results[0].Section, tc.expectedSection) {
				t.Errorf("query %q: top section = %q, want %q (top question: %q, score: %.3f)",
					tc.query, results[0].Section, tc.expectedSection,
					results[0].Question, results[0].Score)
			}
		})
	}
}

// TestFAQ_NoMatch ensures the retriever returns matched=false for queries that
// have no reasonable FAQ answer — drives the model to abstain and offer
// escalation rather than fabricate a policy.
func TestFAQ_NoMatch(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := repos.NewFAQRepo(db)
	if _, err := faq.Ingest(ctx, repo); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	// Domain-adjacent but unanswered queries.
	noMatchQueries := []string{
		"can I bring my pet rabbit on the flight",
		"what is the meaning of life",
		"recommend a Michelin restaurant in Lisbon",
	}
	for _, q := range noMatchQueries {
		matched, _, err := repo.Search(ctx, q, 3)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		if matched {
			t.Errorf("expected matched=false for %q", q)
		}
	}
}

// TestFAQ_Idempotent re-runs ingest and asserts no duplicate rows are created.
func TestFAQ_Idempotent(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := repos.NewFAQRepo(db)
	n1, err := faq.Ingest(ctx, repo)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	n2, err := faq.Ingest(ctx, repo)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if n1 != n2 {
		t.Fatalf("ingest count drift: first=%d second=%d", n1, n2)
	}
	count, err := repo.Count(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != n1 {
		t.Errorf("expected %d chunks in table, got %d", n1, count)
	}
}
