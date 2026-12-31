package auth

import (
	"testing"
)

func TestPhase64PublishSecretAndExtractClientHost(t *testing.T) {
	orig := GetSecretBytes()
	t.Cleanup(func() { publishSecret(orig) })

	custom := []byte("0123456789abcdef0123456789abcdef")
	publishSecret(custom)
	got := GetSecretBytes()
	if string(got) != string(custom) {
		t.Fatalf("publishSecret mismatch: got %q, want %q", got, custom)
	}

	cases := []struct {
		in   string
		want string
	}{
		{"", "unknown"},
		{"   ", "unknown"},
		{"127.0.0.1:8080", "127.0.0.1"},
		{"[::1]:9090", "::1"},
		{"198.51.100.10, 10.0.0.1", "198.51.100.10"},
		{"198.51.100.20:1234, 10.0.0.2", "198.51.100.20"},
		{"bare-host", "bare-host"},
	}
	for _, tc := range cases {
		if got := extractClientHost(tc.in); got != tc.want {
			t.Errorf("extractClientHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
