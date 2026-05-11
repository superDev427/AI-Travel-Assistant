// Package config loads runtime configuration from environment variables and an
// optional .env file. Hand-rolled to keep the dependency surface small.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	AnthropicAPIKey string
	AnthropicModel  string

	AmadeusClientID     string
	AmadeusClientSecret string
	AmadeusBaseURL      string

	OpenMeteoBaseURL          string
	OpenMeteoGeocodingBaseURL string

	ExchangeRateBaseURL   string
	ExchangeRateAccessKey string

	DBPath   string
	HTTPAddr string
	LogLevel string

	// DemoMode is true when no usable ANTHROPIC_API_KEY was provided. The
	// server boots with a scripted DemoClient (keyword-based tool routing)
	// instead of calling Anthropic. Set DEMO_MODE=true explicitly to force
	// demo mode even with a valid key.
	DemoMode bool
}

// Load reads .env (if present in the working directory) then overlays process
// environment variables. Returns an error only for unambiguously broken
// configurations — missing third-party keys are tolerated so `make test` and
// the unit suites can run without secrets.
func Load() (*Config, error) {
	_ = loadDotEnv(".env")

	c := &Config{
		AnthropicAPIKey:           os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:            getenvDefault("ANTHROPIC_MODEL", "claude-sonnet-4-6"),
		AmadeusClientID:           os.Getenv("AMADEUS_CLIENT_ID"),
		AmadeusClientSecret:       os.Getenv("AMADEUS_CLIENT_SECRET"),
		AmadeusBaseURL:            getenvDefault("AMADEUS_BASE_URL", "https://test.api.amadeus.com"),
		OpenMeteoBaseURL:          getenvDefault("OPENMETEO_BASE_URL", "https://api.open-meteo.com"),
		OpenMeteoGeocodingBaseURL: getenvDefault("OPENMETEO_GEOCODING_BASE_URL", "https://geocoding-api.open-meteo.com"),
		ExchangeRateBaseURL:       getenvDefault("EXCHANGERATE_BASE_URL", "https://api.exchangerate.host"),
		ExchangeRateAccessKey:     os.Getenv("EXCHANGERATE_ACCESS_KEY"),
		DBPath:                    getenvDefault("DB_PATH", "./data/app.db"),
		HTTPAddr:                  getenvDefault("HTTP_ADDR", ":8080"),
		LogLevel:                  getenvDefault("LOG_LEVEL", "info"),
	}
	// Demo mode: either explicitly requested via DEMO_MODE=true, or
	// auto-activated when the key is missing/placeholder. In demo mode we
	// boot with a scripted DemoClient so reviewers can exercise the project
	// without an Anthropic key.
	explicitDemo := strings.EqualFold(os.Getenv("DEMO_MODE"), "true")
	keyErr := validateAnthropicKey(c.AnthropicAPIKey)
	if explicitDemo || keyErr != nil {
		c.DemoMode = true
		return c, nil
	}
	return c, nil
}

// validateAnthropicKey rejects empty values, the .env.example placeholder, and
// obviously-malformed keys. The Anthropic API would also reject these — but
// with a generic 401 from the chat UI, which is hard to debug. Catching this
// at startup turns it into an immediate, actionable error.
func validateAnthropicKey(k string) error {
	if k == "" {
		return errors.New(`ANTHROPIC_API_KEY is required.
Set it in .env or as an environment variable:
  ANTHROPIC_API_KEY=sk-ant-api03-<your-real-key>
Get a key at https://console.anthropic.com/settings/keys`)
	}
	// Placeholder from .env.example — a copied-but-unmodified value.
	if k == "sk-ant-..." || strings.HasSuffix(k, "...") || strings.HasSuffix(k, "<your-real-key>") {
		return errors.New(`ANTHROPIC_API_KEY still has the placeholder value "` + k + `".
Replace the placeholder in .env with your real key:
  ANTHROPIC_API_KEY=sk-ant-api03-<your-real-key>
Get a key at https://console.anthropic.com/settings/keys`)
	}
	// All Anthropic keys start with "sk-ant-"; warn if not.
	if !strings.HasPrefix(k, "sk-ant-") {
		return fmt.Errorf(`ANTHROPIC_API_KEY does not look like a valid Anthropic key.
Expected a value starting with "sk-ant-", got something starting with %q.
Check for stray quotes, whitespace, or a wrong value.`, firstN(k, 8))
	}
	return nil
}

// firstN returns the first n characters of s (or all of s if shorter), used
// for safe truncation in error messages.
func firstN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func getenvDefault(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		val = strings.Trim(val, `"'`)
		if _, exists := os.LookupEnv(key); exists {
			continue // existing env wins
		}
		if err := os.Setenv(key, val); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return sc.Err()
}
