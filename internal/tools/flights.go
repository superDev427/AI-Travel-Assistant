package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xm/travel-assistant/internal/providers/amadeus"
)

// FlightProvider is what the flight tool needs from the Amadeus client.
type FlightProvider interface {
	SearchFlights(ctx context.Context, origin, destination, departureDate, returnDate string, adults int) ([]amadeus.FlightOffer, error)
}

func RegisterFlightTool(r *Registry, p FlightProvider) {
	r.Register(Tool{
		Name:        "search_flights",
		Description: "Search for flight offers between two IATA airport codes. Returns up to 5 results with flight number, departure/arrival times, and total price in EUR. Test data is sparse — for an empty result, say so and offer alternative dates. Use the returned flight_number verbatim when the user confirms a booking; do not invent flight numbers.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"origin": map[string]any{
					"type":        "string",
					"description": "Origin IATA airport code, e.g. MAD for Madrid Barajas.",
				},
				"destination": map[string]any{
					"type":        "string",
					"description": "Destination IATA airport code, e.g. LIS for Lisbon.",
				},
				"departure_date": map[string]any{
					"type":        "string",
					"description": "Departure date in ISO format YYYY-MM-DD.",
				},
				"return_date": map[string]any{
					"type":        "string",
					"description": "Optional return date for round trips, ISO YYYY-MM-DD.",
				},
				"adults": map[string]any{
					"type":        "integer",
					"description": "Number of adult passengers (defaults to 1).",
				},
			},
			"required": []string{"origin", "destination", "departure_date"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				Origin        string `json:"origin"`
				Destination   string `json:"destination"`
				DepartureDate string `json:"departure_date"`
				ReturnDate    string `json:"return_date"`
				Adults        int    `json:"adults"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.Origin == "" || in.Destination == "" || in.DepartureDate == "" {
				return jsonString(map[string]any{"error": "origin, destination, and departure_date are required"})
			}
			offers, err := p.SearchFlights(ctx, in.Origin, in.Destination, in.DepartureDate, in.ReturnDate, in.Adults)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{"offers": offers})
		},
	})
}
