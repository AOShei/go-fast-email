package gofastemail

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/AOShei/go-fast-core/rfc822"
)

// TestDecodeBase64 holds decodeBase64 to go-fast-core's rfc822.Base64 and
// rfc822.Base64Bad, which it does in one pass: on chosen inputs, on long
// ones that fill its buffer more than once, and on random ones drawn
// mostly from the alphabet.
func TestDecodeBase64(t *testing.T) {
	const long = "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVo\r\n" // a line of base64
	inputs := []string{
		"", "=", "Q", "QQ", "QQ=", "QQ==", "QUI", "QUJD", "QUJD\r\nREVG", "QU JD\tRE\nVG",
		"QUJD!REVG", "QUJD=!", "QUJD==\r\n", "QUJD=\r\nREVG", "QUJD\x00", "QUJD\xff==", "-_", "QUJD.",
		"=QUJD", "QUJ=D", strings.Repeat(long, 300), strings.Repeat(long, 300) + "*", strings.Repeat("A", 4096),
		strings.Repeat("A", 4097), strings.Repeat("AB", 2049) + "=", strings.Repeat("A", 8191) + "\n",
	}
	check := func(in []byte) {
		t.Helper()
		out, bad := decodeBase64(in)
		if want := rfc822.Base64(in); !bytes.Equal(out, want) || cap(out) != cap(want) {
			t.Errorf("%q: decoded %q (cap %d), want %q (cap %d)", in, out, cap(out), want, cap(want))
		}
		if want := rfc822.Base64Bad(in); bad != want {
			t.Errorf("%q: bad %v, want %v", in, bad, want)
		}
	}
	for _, in := range inputs {
		check([]byte(in))
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	rng := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		in := make([]byte, rng.IntN(10000))
		for i := range in {
			switch r := rng.IntN(1000); {
			case r < 970:
				in[i] = alphabet[rng.IntN(len(alphabet))]
			case r < 990:
				in[i] = "\r\n \t"[rng.IntN(4)]
			case r < 995:
				in[i] = '='
			default:
				in[i] = byte(rng.IntN(256))
			}
		}
		check(in)
	}
}
