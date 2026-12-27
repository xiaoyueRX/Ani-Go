package magnet

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestIsHexInfoHash(t *testing.T) {
	v1 := strings.Repeat("a1", 20)
	v2 := strings.Repeat("b2", 32)
	if !IsHexInfoHash(v1) || !IsHexInfoHash(strings.ToUpper(v1)) {
		t.Fatal("expected valid 40-char hex hash")
	}
	if !IsHexInfoHash(v2) || !IsHexInfoHash(strings.ToUpper(v2)) {
		t.Fatal("expected valid 64-char hex hash")
	}
	for _, bad := range []string{"", "1234", strings.Repeat("z", 40), strings.Repeat("a", 39), strings.Repeat("a", 65)} {
		if IsHexInfoHash(bad) {
			t.Errorf("expected invalid hex hash for %q", bad)
		}
	}
}

func TestNormalizeBTIH(t *testing.T) {
	raw20 := []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb}
	wantHex := hex.EncodeToString(raw20)
	b32 := base32.StdEncoding.EncodeToString(raw20)

	if got := NormalizeBTIH(strings.ToUpper(wantHex)); got != wantHex {
		t.Fatalf("hex normalize got %q want %q", got, wantHex)
	}
	if got := NormalizeBTIH(strings.ToLower(b32)); got != wantHex {
		t.Fatalf("base32 normalize got %q want %q", got, wantHex)
	}
	for _, bad := range []string{"", "short", strings.Repeat("g", 40), strings.Repeat("!", 32)} {
		if got := NormalizeBTIH(bad); got != "" {
			t.Errorf("expected empty for invalid BTIH %q, got %q", bad, got)
		}
	}
}

func TestParse(t *testing.T) {
	raw20 := []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f}
	v1Hex := hex.EncodeToString(raw20)
	v1B32 := base32.StdEncoding.EncodeToString(raw20)
	v2Hex := strings.Repeat("1f", 32)

	t.Run("v1 hex and duplicate matching", func(t *testing.T) {
		h, err := Parse("magnet:?xt=urn:btih:" + strings.ToUpper(v1Hex) + "&xt=urn:btih:" + v1B32 + "&dn=Demo")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if h.V1 != v1Hex || h.V2 != "" {
			t.Fatalf("unexpected hashes: %+v", h)
		}
	})

	t.Run("hybrid v1 and v2", func(t *testing.T) {
		h, err := Parse("magnet:?xt=urn:btih:" + v1B32 + "&xt=urn:btmh:1220" + strings.ToUpper(v2Hex))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if h.V1 != v1Hex || h.V2 != v2Hex {
			t.Fatalf("unexpected hybrid hashes: %+v", h)
		}
	})

	t.Run("v2 only", func(t *testing.T) {
		h, err := Parse("magnet:?xt=urn:btmh:1220" + v2Hex)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if h.V1 != "" || h.V2 != v2Hex {
			t.Fatalf("unexpected v2 hashes: %+v", h)
		}
	})

	t.Run("invalid links", func(t *testing.T) {
		otherV1 := strings.Repeat("22", 20)
		otherV2 := strings.Repeat("33", 32)
		badLinks := []string{
			"",
			"https://example.com/?xt=urn:btih:" + v1Hex,
			"magnet://host/?xt=urn:btih:" + v1Hex,
			"magnet:/path?xt=urn:btih:" + v1Hex,
			"magnet:opaque?xt=urn:btih:" + v1Hex,
			"magnet://user@/?xt=urn:btih:" + v1Hex,
			"magnet:?xt=urn:btih:" + v1Hex + "#frag",
			"magnet:?xt=urn:btih:" + v1Hex + "\n",
			"magnet:?xt=%ZZ",
			"magnet:?dn=no-topic",
			"magnet:?xt=urn:btih:invalid",
			"magnet:?xt=urn:btih:" + v1Hex + "&xt=urn:btih:" + otherV1,
			"magnet:?xt=urn:btmh:1220short",
			"magnet:?xt=urn:btmh:1220" + v2Hex + "&xt=urn:btmh:1220" + otherV2,
		}
		for _, link := range badLinks {
			if _, err := Parse(link); !errors.Is(err, ErrInvalid) {
				t.Errorf("Parse(%q) err = %v, want ErrInvalid", link, err)
			}
		}
	})
}
