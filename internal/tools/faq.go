package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/domain"
)

// FAQRetriever is the subset of FAQRepo lookup_faq needs.
type FAQRetriever interface {
	Search(ctx context.Context, query string, k int) (matched bool, results []domain.FAQResult, err error)
}

func RegisterFAQTool(r *Registry, repo FAQRetriever) {
	r.Register(Tool{
		Name: "lookup_faq",
		Description: "Search the agency FAQ knowledge base. Returns matching Q/A entries with their section and a confidence score in [0,1]. " +
			"You MUST call this before answering ANY question about agency policies, payments, fees, cancellations, refunds, schedule changes, visas, insurance, loyalty, privacy, or escalation procedures. " +
			"If matched=false or scores are low, say \"I don't have that specific information in our FAQ\" and offer to escalate — DO NOT invent policy details. " +
			"When the FAQ answers the question, quote or closely paraphrase the answer and cite the section.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Natural-language search query.",
				},
				"k": map[string]any{
					"type":        "integer",
					"description": "Number of results to return (default 3).",
				},
			},
			"required": []string{"query"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
				K     int    `json:"k"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.Query == "" {
				return jsonString(map[string]any{"matched": false, "error": "query is required"})
			}
			matched, results, err := repo.Search(ctx, in.Query, in.K)
			if err != nil {
				return jsonString(map[string]any{"matched": false, "error": err.Error()})
			}
			return jsonString(map[string]any{
				"matched": matched,
				"results": results,
			})
		},
	})
}
