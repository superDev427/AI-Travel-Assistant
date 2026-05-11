package openmeteo_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xm/travel-assistant/internal/providers/httpx"
	"github.com/xm/travel-assistant/internal/providers/openmeteo"
)

func TestGeocode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("name") != "Paris" {
			t.Errorf("expected name=Paris, got %s", r.URL.Query().Get("name"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{{
				"name": "Paris", "country": "France", "latitude": 48.8534, "longitude": 2.3488, "timezone": "Europe/Paris",
			}},
		})
	}))
	defer srv.Close()

	c := openmeteo.New("", srv.URL, httpx.New(srv.Client()))
	results, err := c.Geocode(context.Background(), "Paris")
	if err != nil {
		t.Fatalf("geocode: %v", err)
	}
	if len(results) != 1 || results[0].Name != "Paris" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestForecast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"daily": map[string]any{
				"time":               []string{"2026-06-12", "2026-06-13"},
				"temperature_2m_max": []float64{24.5, 25.1},
				"temperature_2m_min": []float64{14.0, 15.0},
				"precipitation_sum":  []float64{0, 1.2},
				"weather_code":       []int{1, 61},
			},
		})
	}))
	defer srv.Close()

	c := openmeteo.New(srv.URL, "", httpx.New(srv.Client()))
	days, err := c.Forecast(context.Background(), 48.85, 2.35, "2026-06-12", "2026-06-13")
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if len(days) != 2 || days[0].TemperatureMaxC != 24.5 {
		t.Fatalf("unexpected forecast: %+v", days)
	}
}
