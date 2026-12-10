package clean

import (
	"strings"
	"testing"
	"unsafe"
)

// TestTextNotCopied: text that needs nothing done is returned as it is,
// not copied (a text body of 100 MiB is not held twice), and text that
// does is cleaned as before, by core's cleaning, which only reads it.
func TestTextNotCopied(t *testing.T) {
	plain := strings.Repeat("A line of text.\n\tAnd another.\n", 1000)
	got, n := TextN(plain)
	if got != plain || n != 0 || unsafe.StringData(got) != unsafe.StringData(plain) {
		t.Errorf("plain text: copied, or changed (%d removed)", n)
	}
	for _, c := range []struct{ in, want string }{
		{"a\x00b\r\nc\rd", "ab\nc\nd"},
		{"e\u0301t\u00e9 \ufb01n", "e\u0301t\u00e9 fin"},
		{"", ""},
	} {
		in := strings.Clone(c.in)
		got, _ := TextN(in)
		if got != c.want || in != c.in {
			t.Errorf("TextN(%q) = %q, want %q (input now %q)", c.in, got, c.want, in)
		}
		mapped, _, m := TextMapN(in)
		if mapped != c.want || m.Source(len(mapped)) != len(in) {
			t.Errorf("TextMapN(%q) = %q, end at %d", c.in, mapped, m.Source(len(mapped)))
		}
	}
}
