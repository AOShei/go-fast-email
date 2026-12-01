package gofastemail

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// lowerKey gives what strings.ToLower gives, and the known names without
// a copy.
func TestLowerKey(t *testing.T) {
	names := []string{"", "Received", "received", "RECEIVED", "Message-ID", "Message-Id", "X-Spam-Status",
		"X-Unknown-Field", "x-lower", "Subj\u00c9ct", "\u212aey", "ARC-Authentication-Results", strings.Repeat("A", 40)}
	for _, by := range headerKeys {
		for _, k := range by {
			names = append(names, k, strings.ToUpper(k), strings.ToUpper(k[:1])+k[1:])
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		b := make([]byte, rng.IntN(30))
		for i := range b {
			b[i] = "aAzZ-_0\x80\xc3\x89kK"[rng.IntN(12)]
		}
		names = append(names, string(b))
	}
	for _, n := range names {
		if got, want := lowerKey(n), strings.ToLower(n); got != want {
			t.Errorf("lowerKey(%q) = %q, want %q", n, got, want)
		}
	}
	if n := testing.AllocsPerRun(100, func() { _ = lowerKey("Content-Transfer-Encoding") }); n != 0 {
		t.Errorf("%v allocations for a known name", n)
	}
}

// substg names a property's stream as fmt does, in lowercase.
func TestSubstg(t *testing.T) {
	for _, c := range [][2]uint16{{0, 0}, {0x0037, 0x001F}, {0x3701, 0x000D}, {0xFFFF, 0xFFFF}, {0x1000, 0x0102}} {
		if got, want := substg(c[0], c[1]), fmt.Sprintf("__substg1.0_%04x%04x", c[0], c[1]); got != want {
			t.Errorf("substg(%#x, %#x) = %q, want %q", c[0], c[1], got, want)
		}
	}
}
