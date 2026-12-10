package gofastemail

import (
	"sort"
	"strings"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/rfc822"
)

// bodySource is the body of a MIME part as written: whether there is one
// (ok), where it begins in the message's bytes (-1 when not known: a body
// that was itself decoded from a transfer encoding), its length, its
// transfer encoding, and its bytes. The bytes are kept only as long as
// the places of a text body's blocks may need them (plainText): every
// other use needs the length alone, and a slice of the message's bytes
// holds all of them.
type bodySource struct {
	ok   bool
	raw  []byte
	size int
	at   int
	cte  string
}

// fileOffset returns the offset in the file of the byte at offset off of
// the message's bytes.
func (m *message) fileOffset(off int) int64 {
	n := sort.Search(len(m.shifts), func(i int) bool { return m.shifts[i] > off })
	return m.base + int64(off) + int64(n)
}

// locate gives b the bytes of the message from start to end as its place
// in the file, when the message has one.
func (m *message) locate(b *gofastcore.Block, start, end int) {
	if !m.placed || start < 0 || end < start {
		return
	}
	b.Loc.Offset = m.fileOffset(start)
	b.Loc.Length = m.fileOffset(end) - b.Loc.Offset
}

// fieldSpan returns where the fields of h that keep says to keep stand in
// the message, from the first one's start to the last one's end; ok is
// false when there is none. fields are h's as text, in its order.
func fieldSpan(h rfc822.Header, fields []headerText, keep func(key string) bool) (start, end int, ok bool) {
	for i, f := range h {
		if i >= len(fields) || !keep(fields[i].key) {
			continue
		}
		if !ok || f.Offset < start {
			start = f.Offset
		}
		end = max(end, f.Offset+f.Length)
		ok = true
	}
	return start, end, ok
}

// lineMap takes the start and the end of a line of text cleaned (clean.Text)
// back to the text it was cleaned from, by counting lines: cleaning keeps
// lines one for one, and the blocks of a body begin and end with lines.
// It is used where the text's only line breaks are "\n" and "\r\n" (simple),
// and remembers where the last call stopped, so that places asked for in
// order cost one pass over each text, at the speed of bytes.Count and
// bytes.IndexByte.
type lineMap struct {
	cleaned, decoded string
	// cpos is an offset of cleaned and cline the line breaks before it;
	// dpos is the start of line dline of decoded.
	cpos, cline, dpos, dline int
}

// simpleLines reports whether the only line breaks of decoded are "\n" and
// "\r\n", given cleaned, the text cleaning made of it: cleaning keeps every
// "\n" and writes every other line break (a carriage return alone, a
// vertical tab, a form feed, next line, a line or paragraph separator) as
// one more, so the two have as many "\n" exactly when there is none of
// those.
func simpleLines(decoded, cleaned string) bool {
	return strings.Count(decoded, "\n") == strings.Count(cleaned, "\n")
}

// line returns the number of line breaks of cleaned before offset k.
func (l *lineMap) line(k int) int {
	if k < l.cpos {
		l.cpos, l.cline = 0, 0
	}
	l.cline += strings.Count(l.cleaned[l.cpos:k], "\n")
	l.cpos = k
	return l.cline
}

// lineStart returns where line n (from 0) of decoded begins.
func (l *lineMap) lineStart(n int) int {
	if n < l.dline {
		l.dpos, l.dline = 0, 0
	}
	for l.dline < n {
		i := strings.IndexByte(l.decoded[l.dpos:], '\n')
		if i < 0 {
			return len(l.decoded)
		}
		l.dpos += i + 1
		l.dline++
	}
	return l.dpos
}

// start returns where the line that begins at offset k of cleaned begins
// in decoded.
func (l *lineMap) start(k int) int { return l.lineStart(l.line(k)) }

// end returns where the line that ends at offset k of cleaned (at its line
// break, or the end of the text) ends in decoded, its line break left out.
func (l *lineMap) end(k int) int {
	s := l.lineStart(l.line(k))
	i := strings.IndexByte(l.decoded[s:], '\n')
	if i < 0 {
		return len(l.decoded)
	}
	e := s + i
	if e > s && l.decoded[e-1] == '\r' {
		e--
	}
	return e
}
