package repos_test

import (
	"context"
	"testing"

	"github.com/xm/travel-assistant/internal/faq"
	"github.com/xm/travel-assistant/internal/storage/repos"
	"github.com/xm/travel-assistant/internal/storage/sqlite"
)

// TestFAQ_DebugScores is run on demand to dump raw scores for tuning. Pass
// -run=DebugScores -v to invoke. Skipped by default to keep `make test` quiet.
func TestFAQ_DebugScores(t *testing.T) {
	if testing.Short() {
		t.Skip("debug only")
	}
	t.Skip("on-demand only — re-enable by deleting this line to investigate retrieval scores")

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

	queries := []string{
		"I need to switch my hotel dates",
		"is my credit card info safe",
		"can I get points on this booking",
		"can I bring my pet rabbit on the flight",
		"when will refund clear",
	}
	for _, q := range queries {
		raw, allScores, err := repo.SearchDebug(ctx, q)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		t.Logf("query=%q best_raw=%.3f", q, raw)
		for i, s := range allScores {
			if i >= 5 {
				break
			}
			t.Logf("  [%s] raw=%.3f", s.Label, s.Raw)
		}
	}
}
