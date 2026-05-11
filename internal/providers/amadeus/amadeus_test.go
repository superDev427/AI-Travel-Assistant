package amadeus_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/xm/travel-assistant/internal/providers/amadeus"
	"github.com/xm/travel-assistant/internal/providers/httpx"
)

func TestOAuthAndFlightSearch(t *testing.T) {
	var tokenCalls, flightCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/security/oauth2/token":
			tokenCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "test-token", "expires_in": 1799,
			})
		case "/v2/shopping/flight-offers":
			flightCalls.Add(1)
			if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
				t.Errorf("missing/wrong bearer: %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id": "1",
					"itineraries": []map[string]any{{
						"segments": []map[string]any{{
							"departure":   map[string]any{"iataCode": "MAD", "at": "2026-06-12T07:00:00"},
							"arrival":     map[string]any{"iataCode": "LIS", "at": "2026-06-12T08:30:00"},
							"carrierCode": "IB",
							"number":      "3128",
						}},
					}},
					"price": map[string]any{"total": "84.50", "currency": "EUR"},
				}},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := amadeus.New(srv.URL, "id", "secret", httpx.New(srv.Client()))
	offers, err := c.SearchFlights(context.Background(), "MAD", "LIS", "2026-06-12", "", 1)
	if err != nil {
		t.Fatalf("search flights: %v", err)
	}
	if len(offers) != 1 || offers[0].FlightNumber != "IB3128" || offers[0].PriceTotal != 84.5 {
		t.Fatalf("unexpected offer: %+v", offers)
	}

	// Token is cached → second call should not refetch token.
	if _, err := c.SearchFlights(context.Background(), "MAD", "LIS", "2026-06-12", "", 1); err != nil {
		t.Fatalf("second search: %v", err)
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Errorf("expected token endpoint hit once, got %d", got)
	}
	if got := flightCalls.Load(); got != 2 {
		t.Errorf("expected flight endpoint hit twice, got %d", got)
	}
}

func TestHotelSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/security/oauth2/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok", "expires_in": 1799,
			})
		case "/v1/reference-data/locations/hotels/by-city":
			if got := r.URL.Query().Get("cityCode"); got != "LIS" {
				t.Errorf("expected cityCode=LIS, got %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"hotelId":  "MEMMOALFAMA",
					"name":     "Memmo Alfama",
					"iataCode": "LIS",
					"distance": map[string]any{"value": 1.2, "unit": "KM"},
				}},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := amadeus.New(srv.URL, "id", "secret", httpx.New(srv.Client()))
	hotels, err := c.SearchHotels(context.Background(), "LIS")
	if err != nil {
		t.Fatalf("search hotels: %v", err)
	}
	if len(hotels) != 1 || hotels[0].Name != "Memmo Alfama" {
		t.Fatalf("unexpected hotels: %+v", hotels)
	}
}
