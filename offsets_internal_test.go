package gofastemail

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/rfc822"
	"github.com/go-fast-docs/go-fast-email/internal/clean"
)

// spanText decodes the body bytes raw[start:end] as the part is encoded, a
// base64 span widened to whole groups, in the character set the whole body
// was read in (res), and cleans the text.
func spanText(raw []byte, cte, label, def string, res rfc822.CharsetResult, start, end int) string {
	b := raw[start:end]
	switch strings.ToLower(cte) {
	case "base64":
		// Back to the start of the group the span begins in, and on to
		// the end of the group it ends in.
		chars := 0
		for _, c := range raw[:start] {
			if base64Char(c) {
				chars++
			}
		}
		s := start
		for back := chars % 4; back > 0 && s > 0; s-- {
			if base64Char(raw[s-1]) {
				back--
			}
		}
		e, inGroup := end, 0
		for _, c := range raw[s:end] {
			if base64Char(c) {
				inGroup = (inGroup + 1) % 4
			}
		}
		for ; inGroup != 0 && e < len(raw); e++ {
			if base64Char(raw[e]) {
				inGroup = (inGroup + 1) % 4
			}
		}
		b = rfc822.Base64(raw[s:e])
	case "quoted-printable":
		// To the end of the span's last line: whether an "=" breaks a
		// line softly depends on what follows it there.
		e := end
		if i := bytes.IndexByte(raw[end:], '\n'); i >= 0 {
			e += i
		} else {
			e = len(raw)
		}
		b = rfc822.QuotedPrintable(raw[start:e])
	}
	// UTF-16 is read in the body's byte order: a span may begin with
	// bytes that a decoder starting there takes for a byte order mark.
	set := res.Detected
	if set == "" {
		set = label
	}
	if n := rfc822.NormalizeCharset(set); strings.HasPrefix(n, "utf-16") {
		body := raw
		switch strings.ToLower(cte) {
		case "base64":
			body = rfc822.Base64(raw)
		case "quoted-printable":
			body = rfc822.QuotedPrintable(raw)
		}
		le := strings.HasSuffix(n, "le")
		if len(body) >= 2 && (body[0] == 0xFF && body[1] == 0xFE || body[0] == 0xFE && body[1] == 0xFF) {
			le = body[0] == 0xFF
		}
		mark := []byte{0xFE, 0xFF}
		if le {
			mark = []byte{0xFF, 0xFE}
		}
		b = append(mark, b...)
	}
	var t string
	switch {
	case res.Detected != "":
		t, _ = rfc822.DecodeCharset(res.Detected, b)
	case res.Undetermined:
		t = strings.ToValidUTF8(string(b), "\uFFFD")
	default:
		t, _ = rfc822.DecodeCharsetDefault(label, def, b)
	}
	return clean.Text(t)
}

func base64Char(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/'
}

// inOrder reports whether every word of text is in s, in order. Bytes that
// could not be decoded (U+FFFD, which a run of them may be one of or
// several) and control characters are left out of both.
func inOrder(s, text string) bool {
	s, text = undecoded(s), undecoded(text)
	for _, w := range strings.Fields(text) {
		i := strings.Index(s, w)
		if i < 0 {
			return false
		}
		s = s[i+len(w):]
	}
	return true
}

// checkSpans makes every body block's place be checked while f runs: the
// bytes there, decoded, hold the block's words in order.
// countOnly, for held-out files, counts what fails and names nothing.
var countOnly = os.Getenv("GOFASTEMAIL_COUNT_ONLY") != ""

// byEncoding counts the body blocks checked by transfer encoding, and
// failed the checks that failed.
var byEncoding = map[string]int{}
var failed int

func checkSpans(t *testing.T, name string, f func()) (checked int) {
	t.Helper()
	spanCheck = func(raw []byte, cte, label, def string, res rfc822.CharsetResult, start, end int, text string) {
		checked++
		byEncoding[strings.ToLower(cte)]++
		if got := spanText(raw, cte, label, def, res, start, end); !inOrder(got, text) {
			failed++
			if !countOnly {
				t.Errorf("%s: block %q at %d..%d (%s, %q) holds %q", name, clip(text), start, end, cte, label, clip(got))
			}
		}
	}
	defer func() { spanCheck = nil }()
	f()
	return checked
}

func clip(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}

// checkHeaderPlaces checks the blocks of each message that are made of its
// header fields (the heading, the headers block, the headers note): the
// bytes at their place in the file are header fields, whole, and among
// them are the fields each line of the block comes from (the subject for
// the heading; for the other blocks, the field each "Name: value" line
// names, and a mailbox's "From " line where the note begins with it).
// What the fields' values decode to is the header reader's, not checked
// here.
func checkHeaderPlaces(t *testing.T, name string, file []byte, doc *gofastcore.Document) {
	t.Helper()
	for _, p := range doc.Parts {
		for _, b := range p.Blocks {
			note := b.Attrs[gofastcore.AttrNoteType] == NoteHeaders
			isHead := b.Kind == gofastcore.KindHeading || b.Attrs[AttrRole] == RoleHeaders || note
			if !isHead || b.Loc.Length == 0 {
				continue
			}
			o, n := b.Loc.Offset, b.Loc.Length
			if o < 0 || o+n > int64(len(file)) {
				t.Errorf("%s: %q at %d+%d, past the file", name, clip(b.Text), o, n)
				continue
			}
			raw := file[o : o+n]
			lines := strings.Split(b.Text, "\n")
			fields := raw
			if note && doc.Source.Format == "mbox" && strings.HasPrefix(b.Text, "From ") {
				// A mailbox's "From " line, and then the message's bytes,
				// unquoted as the mailbox reader unquotes them.
				if !bytes.HasPrefix(raw, []byte("From ")) {
					t.Errorf("%s: the headers note does not begin at its \"From \" line: %q", name, clip(string(raw)))
				}
				_, rest, _ := bytes.Cut(raw, []byte("\n"))
				fields, _ = unquote(bytes.Clone(rest))
				lines = lines[1:]
			}
			// After a field of the check's own, so that a field beginning
			// "From " is not taken for a mailbox's "From " line; but a
			// mailbox message's own bytes are read as the reader reads
			// them, a first "From " line skipped.
			lead := []byte("X-Check: 1\n")
			if note && doc.Source.Format == "mbox" {
				lead = nil
			}
			h, at, _ := rfc822.ParseHeader(append(append(lead, fields...), "\n\n"...), 0)
			if lead != nil {
				h = h[min(1, len(h)):]
			}
			if want := len(lead) + len(fields); at < want {
				t.Errorf("%s: %s %q at %d+%d is not header fields, whole: %q", name, b.Kind, clip(b.Text), o, n, clip(string(raw)))
				continue
			}
			names := map[string]bool{}
			for _, f := range h {
				names[strings.ToLower(clean.Line(f.Name))] = true
			}
			if b.Kind == gofastcore.KindHeading {
				lines = []string{"Subject: x"}
			}
			for _, l := range lines {
				if strings.HasPrefix(l, "Attachments: ") {
					continue // the names of the attachments, not a field
				}
				field, _, ok := strings.Cut(l, ":")
				if ok && !names[strings.ToLower(strings.TrimSpace(field))] {
					t.Errorf("%s: %s line %q: no %q field at %d+%d: %q", name, b.Kind, clip(l), field, o, n, clip(string(raw)))
				}
			}
		}
	}
}

// TestCorpusPlaces checks the places of the blocks of every mail file of
// the shared corpus's dev set (GOFASTEMAIL_CORPUS, the corpus's dev
// directory; held-out files are not read here).
func TestCorpusPlaces(t *testing.T) {
	dir := os.Getenv("GOFASTEMAIL_CORPUS")
	if dir == "" {
		t.Skip("GOFASTEMAIL_CORPUS not set")
	}
	files, checked := 0, 0
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".eml" && ext != ".mbox" && ext != ".mbx" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		files++
		checked += checkSpans(t, path, func() {
			doc, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), &gofastcore.Options{Name: filepath.Base(path)})
			if err == nil {
				checkHeaderPlaces(t, path, data, doc)
			}
		})
		return nil
	})
	t.Logf("%d files, %d body blocks checked (by transfer encoding: %v), %d checks failed", files, checked, byEncoding, failed)
	if countOnly && failed > 0 {
		t.Errorf("%d checks failed", failed)
	}
}

func undecoded(s string) string {
	return strings.Map(func(r rune) rune {
		// U+FEFF too: at the start of a span, its bytes are a byte order
		// mark to a decoder that begins there.
		if r == '\uFFFD' || r == '\uFEFF' || r < 0x20 && r != '\n' && r != '\t' || r == 0x7F {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
}
