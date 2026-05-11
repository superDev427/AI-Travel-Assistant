// Package exchangerate wraps exchangerate.host (Apilayer) for currency
// conversion. The free tier requires an access_key passed as a query
// parameter; without it the service returns 401.
package exchangerate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/xm/travel-assistant/internal/providers/httpx"
)

type Client struct {
	BaseURL   string
	AccessKey string
	HTTP      *httpx.Client
}

func New(baseURL, accessKey string, http *httpx.Client) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), AccessKey: accessKey, HTTP: http}
}

// ConvertResult is the normalised output the tool surface exposes to the LLM.
type ConvertResult struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Amount float64 `json:"amount"`
	Rate   float64 `json:"rate"`
	Result float64 `json:"result"`
	Date   string  `json:"date"`
}

// Convert performs `amount` of `from` → `to`. If amount is 0, the rate alone
// is returned (result = rate).
func (c *Client) Convert(ctx context.Context, from, to string, amount float64) (*ConvertResult, error) {
	if from == "" || to == "" {
		return nil, fmt.Errorf("from and to are required")
	}
	if amount <= 0 {
		amount = 1
	}
	u, err := url.Parse(c.BaseURL + "/convert")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("from", strings.ToUpper(from))
	q.Set("to", strings.ToUpper(to))
	q.Set("amount", strconv.FormatFloat(amount, 'f', -1, 64))
	if c.AccessKey != "" {
		q.Set("access_key", c.AccessKey)
	}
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
		return nil, fmt.Errorf("exchangerate convert: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Success bool `json:"success"`
		Query   struct {
			From   string  `json:"from"`
			To     string  `json:"to"`
			Amount float64 `json:"amount"`
		} `json:"query"`
		Info struct {
			Rate float64 `json:"rate"`
		} `json:"info"`
		Result float64 `json:"result"`
		Date   string  `json:"date"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return &ConvertResult{
		From:   body.Query.From,
		To:     body.Query.To,
		Amount: body.Query.Amount,
		Rate:   body.Info.Rate,
		Result: body.Result,
		Date:   body.Date,
	}, nil
}
