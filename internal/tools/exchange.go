package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/providers/exchangerate"
)

type ExchangeProvider interface {
	Convert(ctx context.Context, from, to string, amount float64) (*exchangerate.ConvertResult, error)
}

func RegisterExchangeTool(r *Registry, p ExchangeProvider) {
	r.Register(Tool{
		Name:        "get_exchange_rate",
		Description: "Convert a monetary amount between currencies using the current exchange rate. Default agency currency is EUR — only call this tool when the user explicitly asks about another currency or asks to compare prices. Do not invent FX rates.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"from": map[string]any{
					"type":        "string",
					"description": "Source currency ISO-4217 code (e.g. EUR).",
				},
				"to": map[string]any{
					"type":        "string",
					"description": "Target currency ISO-4217 code (e.g. USD).",
				},
				"amount": map[string]any{
					"type":        "number",
					"description": "Amount in the source currency. Optional; defaults to 1 (returns the unit rate).",
				},
			},
			"required": []string{"from", "to"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				From   string  `json:"from"`
				To     string  `json:"to"`
				Amount float64 `json:"amount"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.From == "" || in.To == "" {
				return jsonString(map[string]any{"error": "from and to currency codes are required"})
			}
			res, err := p.Convert(ctx, in.From, in.To, in.Amount)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(res)
		},
	})
}
