// Package openmeteo wraps the Open-Meteo geocoding and forecast endpoints.
// No API key is required.
package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/xm/travel-assistant/internal/providers/httpx"
)

type Client struct {
	BaseURL          string
	GeocodingBaseURL string
	HTTP             *httpx.Client
}

func New(baseURL, geocodingBaseURL string, http *httpx.Client) *Client {
	return &Client{BaseURL: baseURL, GeocodingBaseURL: geocodingBaseURL, HTTP: http}
}

// GeocodeResult is one match returned by the geocoding endpoint.
type GeocodeResult struct {
	Name      string  `json:"name"`
	Country   string  `json:"country"`
	Admin1    string  `json:"admin1"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
}

// Geocode resolves a free-text place name to coordinates.
func (c *Client) Geocode(ctx context.Context, query string) ([]GeocodeResult, error) {
	u, err := url.Parse(c.GeocodingBaseURL + "/v1/search")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("name", query)
	q.Set("count", "5")
	q.Set("language", "en")
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openmeteo geocode: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Results []GeocodeResult `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Results, nil
}

// DailyForecast is one day's summary from the forecast endpoint.
type DailyForecast struct {
	Date             string  `json:"date"`
	TemperatureMaxC  float64 `json:"temperature_max_c"`
	TemperatureMinC  float64 `json:"temperature_min_c"`
	PrecipitationMM  float64 `json:"precipitation_mm"`
	WeatherCode      int     `json:"weather_code"`
}

// Forecast pulls daily max/min temperature and precipitation between
// startDate and endDate (inclusive). Open-Meteo serves up to 16 days into the
// future; for longer-horizon queries the caller should fall back to climatology.
func (c *Client) Forecast(ctx context.Context, lat, lon float64, startDate, endDate string) ([]DailyForecast, error) {
	u, err := url.Parse(c.BaseURL + "/v1/forecast")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%.4f", lat))
	q.Set("longitude", fmt.Sprintf("%.4f", lon))
	q.Set("daily", "temperature_2m_max,temperature_2m_min,precipitation_sum,weather_code")
	q.Set("timezone", "auto")
	q.Set("start_date", startDate)
	q.Set("end_date", endDate)
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openmeteo forecast: HTTP %d", resp.StatusCode)
	}

	var body struct {
		Daily struct {
			Time            []string  `json:"time"`
			TempMax         []float64 `json:"temperature_2m_max"`
			TempMin         []float64 `json:"temperature_2m_min"`
			PrecipitationMM []float64 `json:"precipitation_sum"`
			WeatherCode     []int     `json:"weather_code"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}

	out := make([]DailyForecast, 0, len(body.Daily.Time))
	for i, day := range body.Daily.Time {
		df := DailyForecast{Date: day}
		if i < len(body.Daily.TempMax) {
			df.TemperatureMaxC = body.Daily.TempMax[i]
		}
		if i < len(body.Daily.TempMin) {
			df.TemperatureMinC = body.Daily.TempMin[i]
		}
		if i < len(body.Daily.PrecipitationMM) {
			df.PrecipitationMM = body.Daily.PrecipitationMM[i]
		}
		if i < len(body.Daily.WeatherCode) {
			df.WeatherCode = body.Daily.WeatherCode[i]
		}
		out = append(out, df)
	}
	return out, nil
}
