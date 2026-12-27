package agent

import "testing"

func TestNormalizeEndpoint(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"www.1570010.xyz", "https://www.1570010.xyz"},
		{"https://www.1570010.xyz/", "https://www.1570010.xyz"},
		{"http://www.1570010.xyz/", "http://www.1570010.xyz"},
		{"wss://www.1570010.xyz/", "https://www.1570010.xyz"},
		{"ws://127.0.0.1:25774/", "http://127.0.0.1:25774"},
		{"127.0.0.1:25774", "http://127.0.0.1:25774"},
		{"localhost:25774", "http://localhost:25774"},
		{"panel.example.com:443", "https://panel.example.com:443"},
		{"", ""},
	}

	for _, tc := range cases {
		if got := normalizeEndpoint(tc.in); got != tc.want {
			t.Errorf("normalizeEndpoint(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
