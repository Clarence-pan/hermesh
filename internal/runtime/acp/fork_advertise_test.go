package acp

import "testing"

func TestSessionForkAdvertised(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"object", `{"agentCapabilities":{"sessionCapabilities":{"fork":{}}}}`, true},
		{"missing", `{"agentCapabilities":{"sessionCapabilities":{}}}`, false},
		{"null", `{"agentCapabilities":{"sessionCapabilities":{"fork":null}}}`, false},
		{"false", `{"agentCapabilities":{"sessionCapabilities":{"fork":false}}}`, false},
		{"invalid", `{`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionForkAdvertised([]byte(tc.raw)); got != tc.want {
				t.Fatalf("sessionForkAdvertised(%s) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}
