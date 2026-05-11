package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/providers/amadeus"
)

type HotelProvider interface {
	SearchHotels(ctx context.Context, cityCode string) ([]amadeus.HotelOffer, error)
}

func RegisterHotelTool(r *Registry, p HotelProvider) {
	r.Register(Tool{
		Name:        "search_hotels",
		Description: "List up to 5 hotels in a city by IATA city code. Returns hotel name and distance from city centre. The test environment returns reference data, not real-time availability; treat returned hotels as candidates rather than confirmed availability. Use the returned hotel name verbatim when the user confirms a booking — do not invent hotel names.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"city_code": map[string]any{
					"type":        "string",
					"description": "IATA city code (e.g. LIS for Lisbon, PAR for Paris).",
				},
				"check_in": map[string]any{
					"type":        "string",
					"description": "Check-in date YYYY-MM-DD (recorded for context, but the test endpoint does not filter by date).",
				},
				"check_out": map[string]any{
					"type":        "string",
					"description": "Check-out date YYYY-MM-DD.",
				},
				"adults": map[string]any{
					"type":        "integer",
					"description": "Number of adult guests (defaults to 1).",
				},
			},
			"required": []string{"city_code"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				CityCode string `json:"city_code"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.CityCode == "" {
				return jsonString(map[string]any{"error": "city_code is required"})
			}
			hotels, err := p.SearchHotels(ctx, in.CityCode)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{"hotels": hotels})
		},
	})
}
