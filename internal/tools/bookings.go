package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xm/travel-assistant/internal/domain"
)

// BookingStore is the subset of BookingRepo the booking tools need.
type BookingStore interface {
	Create(ctx context.Context, b *domain.Booking) error
	ListByCustomer(ctx context.Context, customerName string) ([]domain.Booking, error)
}

func RegisterBookingTools(r *Registry, repo BookingStore) {
	r.Register(Tool{
		Name:        "list_bookings",
		Description: "List existing bookings for a customer. Use this whenever the user asks to see their trips, references a prior booking, or asks \"do I already have a trip to X?\".",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"customer_name": map[string]any{
					"type":        "string",
					"description": "Customer's full name to filter by (case-insensitive).",
				},
			},
			"required": []string{"customer_name"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				CustomerName string `json:"customer_name"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			if in.CustomerName == "" {
				return jsonString(map[string]any{"error": "customer_name is required"})
			}
			bookings, err := repo.ListByCustomer(ctx, in.CustomerName)
			if err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{"bookings": bookings})
		},
	})

	r.Register(Tool{
		Name: "create_booking",
		Description: "Persist a confirmed trip to the agency's local database. " +
			"BEFORE calling this, you MUST confirm all six fields back to the user verbatim and get an explicit yes. " +
			"flight_number must come from a prior search_flights result and hotel_name must come from a prior search_hotels result — do NOT invent these. " +
			"This call mocks the external supplier confirmation (no real booking is made) but the local record is the source of truth for \"booked\".",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"customer_name": map[string]any{"type": "string", "description": "Full name on the booking."},
				"start_date":    map[string]any{"type": "string", "description": "Trip start date (ISO YYYY-MM-DD)."},
				"end_date":      map[string]any{"type": "string", "description": "Trip end date (ISO YYYY-MM-DD)."},
				"destination":   map[string]any{"type": "string", "description": "Destination city or area, human-readable."},
				"flight_number": map[string]any{"type": "string", "description": "Flight number from search_flights (e.g. IB3128)."},
				"hotel_name":    map[string]any{"type": "string", "description": "Hotel name from search_hotels."},
			},
			"required": []string{"customer_name", "start_date", "end_date", "destination", "flight_number", "hotel_name"},
		},
		Handle: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				CustomerName string `json:"customer_name"`
				StartDate    string `json:"start_date"`
				EndDate      string `json:"end_date"`
				Destination  string `json:"destination"`
				FlightNumber string `json:"flight_number"`
				HotelName    string `json:"hotel_name"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", fmt.Errorf("invalid input: %w", err)
			}
			missing := []string{}
			if in.CustomerName == "" {
				missing = append(missing, "customer_name")
			}
			if in.StartDate == "" {
				missing = append(missing, "start_date")
			}
			if in.EndDate == "" {
				missing = append(missing, "end_date")
			}
			if in.Destination == "" {
				missing = append(missing, "destination")
			}
			if in.FlightNumber == "" {
				missing = append(missing, "flight_number")
			}
			if in.HotelName == "" {
				missing = append(missing, "hotel_name")
			}
			if len(missing) > 0 {
				return jsonString(map[string]any{
					"error": fmt.Sprintf("missing required fields: %s", strings.Join(missing, ", ")),
				})
			}

			b := &domain.Booking{
				ID:                       "bk_" + uuid.NewString(),
				CustomerName:             in.CustomerName,
				StartDate:                in.StartDate,
				EndDate:                  in.EndDate,
				Destination:              in.Destination,
				FlightNumber:             in.FlightNumber,
				HotelName:                in.HotelName,
				SupplierConfirmationMock: mockSupplierConfirmation(),
			}
			if err := repo.Create(ctx, b); err != nil {
				return jsonString(map[string]any{"error": err.Error()})
			}
			return jsonString(map[string]any{
				"status":  "confirmed",
				"booking": b,
			})
		},
	})
}

// mockSupplierConfirmation generates a synthetic confirmation ID to stand in
// for the real supplier API. The assignment requires the external booking
// call be mocked; the local DB row is the source of truth.
func mockSupplierConfirmation() string {
	return fmt.Sprintf("MOCK-%s-%s",
		strings.ToUpper(uuid.NewString()[:6]),
		time.Now().UTC().Format("20060102"))
}
