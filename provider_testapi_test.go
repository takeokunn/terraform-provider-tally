//go:build tallytest

package main

import (
	"testing"

	tallyprovider "github.com/takeokunn/terraform-provider-tally/internal/provider"
)

func TestTestAPIRequiresLoopback(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		valid    bool
	}{
		{"http://127.0.0.1:1234", true},
		{"http://[::1]:1234", true},
		{"http://localhost:1234", false},
		{"http://192.0.2.1:1234", false},
		{"https://127.0.0.1:1234", false},
		{"http://127.0.0.1:1234/path", false},
		{"", false},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			t.Setenv("TALLY_TEST_API", tc.endpoint)
			t.Setenv("TALLY_API_KEY", "test-key")
			p := newProvider("test")().(*tallyprovider.Tally)
			_, err := p.Client()
			if (err == nil) != tc.valid {
				t.Fatalf("endpoint accepted = %t, want %t", err == nil, tc.valid)
			}
		})
	}
}
