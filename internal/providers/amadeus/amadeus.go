// Package amadeus wraps the Amadeus Self-Service flight and hotel search
// endpoints. The test environment (https://test.api.amadeus.com) returns a
// limited set of test routes — for unknown city pairs results may be empty.
package amadeus

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xm/travel-assistant/internal/providers/httpx"
)

type Client struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	HTTP         *httpx.Client

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

func New(baseURL, clientID, clientSecret string, http *httpx.Client) *Client {
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		ClientID:     clientID,
		ClientSecret: clientSecret,
		HTTP:         http,
	}
}

// token returns a non-expired bearer token, refreshing if necessary. A 60s
// safety margin is applied so we never present a token that expires mid-flight.
func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken != "" && time.Now().Before(c.expiresAt.Add(-60*time.Second)) {
		return c.accessToken, nil
	}

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	req, err := http.NewRequest(http.MethodPost,
		c.BaseURL+"/v1/security/oauth2/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTP.Do(ctx, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("amadeus token: HTTP %d", resp.StatusCode)
	}

	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("amadeus token: empty access_token")
	}
	c.accessToken = body.AccessToken
	c.expiresAt = time.Now().Add(time.Duration(body.ExpiresIn) * time.Second)
	return c.accessToken, nil
}

// FlightOffer is a flattened view of an Amadeus flight-offers result.
type FlightOffer struct {
	ID             string  `json:"id"`
	OriginCode     string  `json:"origin_code"`
	DestinationCode string `json:"destination_code"`
	DepartureTime  string  `json:"departure_time"`
	ArrivalTime    string  `json:"arrival_time"`
	Carrier        string  `json:"carrier"`
	FlightNumber   string  `json:"flight_number"`
	PriceTotal     float64 `json:"price_total"`
	PriceCurrency  string  `json:"price_currency"`
}

// SearchFlights queries POST /v2/shopping/flight-offers.
func (c *Client) SearchFlights(ctx context.Context, origin, destination, departureDate, returnDate string, adults int) ([]FlightOffer, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(c.BaseURL + "/v2/shopping/flight-offers")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("originLocationCode", strings.ToUpper(origin))
	q.Set("destinationLocationCode", strings.ToUpper(destination))
	q.Set("departureDate", departureDate)
	if returnDate != "" {
		q.Set("returnDate", returnDate)
	}
	if adults <= 0 {
		adults = 1
	}
	q.Set("adults", strconv.Itoa(adults))
	q.Set("max", "5")
	q.Set("currencyCode", "EUR")
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := c.HTTP.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("amadeus flights: HTTP %d", resp.StatusCode)
	}

	var raw struct {
		Data []struct {
			ID         string `json:"id"`
			Itineraries []struct {
				Segments []struct {
					Departure struct {
						IataCode string `json:"iataCode"`
						At       string `json:"at"`
					} `json:"departure"`
					Arrival struct {
						IataCode string `json:"iataCode"`
						At       string `json:"at"`
					} `json:"arrival"`
					CarrierCode string `json:"carrierCode"`
					Number      string `json:"number"`
				} `json:"segments"`
			} `json:"itineraries"`
			Price struct {
				Total    string `json:"total"`
				Currency string `json:"currency"`
			} `json:"price"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	out := make([]FlightOffer, 0, len(raw.Data))
	for _, d := range raw.Data {
		if len(d.Itineraries) == 0 || len(d.Itineraries[0].Segments) == 0 {
			continue
		}
		first := d.Itineraries[0].Segments[0]
		last := d.Itineraries[0].Segments[len(d.Itineraries[0].Segments)-1]
		price, _ := strconv.ParseFloat(d.Price.Total, 64)
		out = append(out, FlightOffer{
			ID:              d.ID,
			OriginCode:      first.Departure.IataCode,
			DestinationCode: last.Arrival.IataCode,
			DepartureTime:   first.Departure.At,
			ArrivalTime:     last.Arrival.At,
			Carrier:         first.CarrierCode,
			FlightNumber:    first.CarrierCode + first.Number,
			PriceTotal:      price,
			PriceCurrency:   d.Price.Currency,
		})
	}
	return out, nil
}

// HotelOffer is a flattened view of an Amadeus hotel-list result.
type HotelOffer struct {
	HotelID  string  `json:"hotel_id"`
	Name     string  `json:"name"`
	CityCode string  `json:"city_code"`
	Distance float64 `json:"distance_km_from_city_centre"`
}

// SearchHotels queries /v1/reference-data/locations/hotels/by-city. This is
// intentionally simple — the full hotel-offer flow (by-city → hotel-offers) is
// out of scope for the take-home; we surface enough info for the model to
// confirm a hotel choice before booking.
func (c *Client) SearchHotels(ctx context.Context, cityCode string) ([]HotelOffer, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(c.BaseURL + "/v1/reference-data/locations/hotels/by-city")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("cityCode", strings.ToUpper(cityCode))
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := c.HTTP.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("amadeus hotels: HTTP %d", resp.StatusCode)
	}

	var raw struct {
		Data []struct {
			HotelID  string  `json:"hotelId"`
			Name     string  `json:"name"`
			IataCode string  `json:"iataCode"`
			Distance struct {
				Value float64 `json:"value"`
				Unit  string  `json:"unit"`
			} `json:"distance"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]HotelOffer, 0, len(raw.Data))
	for i, h := range raw.Data {
		if i >= 5 {
			break
		}
		dist := h.Distance.Value
		if h.Distance.Unit == "MI" {
			dist = dist * 1.609
		}
		out = append(out, HotelOffer{
			HotelID:  h.HotelID,
			Name:     h.Name,
			CityCode: h.IataCode,
			Distance: dist,
		})
	}
	return out, nil
}
