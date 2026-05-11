package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/providers/openmeteo"
)

// WeatherProvider is the subset of the Open-Meteo client the weather/geocode
// tools depend on. Defined as an interface so tests can swap in a fake.
type WeatherProvider interface {
	Geocode(ctx context.Context, query string) ([]openmeteo.GeocodeResult, error)
	Forecast(ctx context.Context, lat, lon float64, startDate, endDate string) ([]openmeteo.DailyForecast, error)
}

// RegisterWeatherTools attaches geocode_destination and get_weather to the
// registry.
func RegisterWeatherTools(r *Registry, p WeatherProvider) {
	r.Register(Tool{
		Name:        "geocode_destination",
		Description: "Resolve a destination name (e.g. \"Paris\" or \"Lisbon, Portugal\") to latitude/longitude and timezone. Call this before get_weather, and before recommending a destination, so you have coordinates to ground subsequent calls.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Free-text place name, optionally with country (e.g. \"Lisbon\" or \"Paris, France\").",
				},
			},
			"required": []string{"query"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.Query == "" {
				return jsonString(map[string]any{"error": "query is required"})
			}
			results, err := p.Geocode(ctx, in.Query)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{"results": results})
		},
	})

	r.Register(Tool{
		Name:        "get_weather",
		Description: "Get daily weather (max/min temperature in Celsius, precipitation in mm) for a coordinate over a date window. Open-Meteo serves up to ~16 days of forecast; for dates further out, the call may fail — say so and suggest a closer date rather than inventing weather. Always use coordinates from geocode_destination — do NOT pass a city name.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"latitude":   map[string]any{"type": "number", "description": "Latitude in decimal degrees."},
				"longitude":  map[string]any{"type": "number", "description": "Longitude in decimal degrees."},
				"start_date": map[string]any{"type": "string", "description": "Start date in ISO format YYYY-MM-DD."},
				"end_date":   map[string]any{"type": "string", "description": "End date in ISO format YYYY-MM-DD (inclusive)."},
			},
			"required": []string{"latitude", "longitude", "start_date", "end_date"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
				StartDate string  `json:"start_date"`
				EndDate   string  `json:"end_date"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.StartDate == "" || in.EndDate == "" {
				return jsonString(map[string]any{"error": "start_date and end_date are required (YYYY-MM-DD)"})
			}
			days, err := p.Forecast(ctx, in.Latitude, in.Longitude, in.StartDate, in.EndDate)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{"daily": days})
		},
	})
}
