package config

import (
	"strings"
	"testing"
)

func TestValidateAnthropicKey(t *testing.T) {
	cases := []struct {
		name      string
		key       string
		wantError bool
		errSubstr string
	}{
		{"empty", "", true, "required"},
		{"placeholder verbatim", "sk-ant-...", true, "placeholder"},
		{"placeholder dot-suffix", "sk-ant-api03-...", true, "placeholder"},
		{"placeholder template", "sk-ant-<your-real-key>", true, "placeholder"},
		{"wrong prefix", "AKIAEXAMPLEKEYNOTANTHROPIC", true, "valid Anthropic key"},
		{"missing prefix", "abc123def456", true, "valid Anthropic key"},
		{"realistic", "sk-ant-api03-aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789", false, ""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := validateAnthropicKey(tc.key)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("expected error to contain %q, got: %v", tc.errSubstr, err)
				}
				return
			}
			if err != nil {
				t.Errorf("expected no error, got: %v", err)
			}
		})
	}
}
