package gofastemail

import "encoding/base64"

// The kinds of byte in base64 text, for decodeBase64.
const (
	b64Other = iota // outside the alphabet: a sign of damage
	b64Char         // of the alphabet
	b64Pad          // "="
	b64Space        // line breaks, spaces and tabs
)

var b64Kind = func() (k [256]uint8) {
	for c := 'A'; c <= 'Z'; c++ {
		k[c], k[c+'a'-'A'] = b64Char, b64Char
	}
	for c := '0'; c <= '9'; c++ {
		k[c] = b64Char
	}
	k['+'], k['/'], k['='] = b64Char, b64Char, b64Pad
	k['\r'], k['\n'], k[' '], k['\t'] = b64Space, b64Space, b64Space, b64Space
	return k
}()

// decodeBase64 is go-fast-core's rfc822.Base64 and rfc822.Base64Bad in one
// pass over in: the decoded bytes, as Base64 gives them (characters
// outside the alphabet skipped, decoding stopped at the first "=", a short
// last group decoded as far as it goes), and whether in holds anything
// but the alphabet, padding and white space, as Base64Bad reports it.
// TestDecodeBase64 holds it to the two.
func decodeBase64(in []byte) (out []byte, bad bool) {
	out = make([]byte, 0, len(in)/4*3+3)
	var buf [4096]byte // a multiple of 4
	n := 0
	flush := func(final bool) {
		k := n
		if !final {
			k -= k % 4
		} else if k%4 == 1 { // one character is no byte
			k--
		}
		dst := out[len(out) : len(out)+base64.RawStdEncoding.DecodedLen(k)]
		m, _ := base64.RawStdEncoding.Decode(dst, buf[:k])
		out = out[:len(out)+m]
		n = copy(buf[:], buf[k:n])
	}
	i := 0
loop:
	for ; i < len(in); i++ {
		switch c := in[i]; b64Kind[c] {
		case b64Char:
			buf[n] = c
			n++
			if n == len(buf) {
				flush(false)
			}
		case b64Pad:
			break loop
		case b64Other:
			bad = true
		}
	}
	// After the padding nothing is decoded, but all of in is checked.
	for ; i < len(in) && !bad; i++ {
		bad = b64Kind[in[i]] == b64Other
	}
	flush(true)
	return out, bad
}
