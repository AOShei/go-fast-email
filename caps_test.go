package gofastemail_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

// The tests here check that a fixed bound of this library that cuts or
// leaves out content says so, once per part, and that a warning that can
// be given for many values is given once per part.

// warnings returns the warnings of the part with the given code.
func warnings(p *gofastcore.Part, code string) []gofastcore.Warning {
	var out []gofastcore.Warning
	for _, w := range p.Warnings {
		if w.Code == code {
			out = append(out, w)
		}
	}
	return out
}

// wordWarnings returns the part's warnings of encoded words left as
// written (a long subject also has the part name cut).
func wordWarnings(p *gofastcore.Part) []gofastcore.Warning {
	var out []gofastcore.Warning
	for _, w := range warnings(p, gofastcore.WarnLimitExceeded) {
		if strings.HasPrefix(w.Message, "encoded words") {
			out = append(out, w)
		}
	}
	return out
}

// one checks that the part has exactly one warning with the code and
// that its message holds every given text.
func one(t *testing.T, p *gofastcore.Part, code string, holds ...string) gofastcore.Warning {
	t.Helper()
	ws := warnings(p, code)
	if len(ws) != 1 {
		t.Fatalf("%d warnings %s, want 1: %+v", len(ws), code, p.Warnings)
	}
	for _, h := range holds {
		if !strings.Contains(ws[0].Message, h) {
			t.Errorf("%s message %q does not hold %q", code, ws[0].Message, h)
		}
	}
	return ws[0]
}

// A file name longer than the bound is cut in the middle, keeping its
// extension, with one limit.exceeded for the part.
func TestLongFileName(t *testing.T) {
	long := strings.Repeat("n", 5000) + ".pdf"
	msg := "From: a@example.com\nSubject: names\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n"
	for i := range 2 {
		msg += fmt.Sprintf("--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=\"%d%s\"\n\n%%PDF\n", i, long)
	}
	msg += "--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=\"" + strings.Repeat("m", 300) + ".pdf\"\n\n%PDF\n--b--\n"
	var got []seen
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(&got)})
	if len(got) != 3 {
		t.Fatalf("%d children", len(got))
	}
	for _, g := range got[:2] {
		if len(g.name) > 4096 || !strings.HasSuffix(g.name, "n\u2026.pdf") {
			t.Errorf("name of %d bytes ends %q", len(g.name), g.name[len(g.name)-12:])
		}
	}
	if got[2].name != strings.Repeat("m", 300)+".pdf" {
		t.Errorf("a name of 304 bytes is %d bytes", len(got[2].name))
	}
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "longer than 4096 bytes", "(2 names)")

	// In an Outlook message too.
	data := msgtest.Build(msgtest.Msg{
		Props: []msgtest.Prop{{ID: 0x0037, Value: "names"}},
		Attachments: []msgtest.Attachment{{Props: []msgtest.Prop{
			{ID: 0x3707, Value: long}, {ID: 0x3705, Value: int32(1)}, {ID: 0x3701, Value: []byte("%PDF")},
		}}},
	})
	got = nil
	doc = extractBytes(t, data, &gofastcore.Options{Child: dispatcher(&got)})
	if len(got) != 1 || len(got[0].name) > 4096 || !strings.HasSuffix(got[0].name, "\u2026.pdf") {
		t.Fatalf("msg children %d", len(got))
	}
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "(1 name)")
}

func extractBytes(t *testing.T, data []byte, opts *gofastcore.Options) *gofastcore.Document {
	t.Helper()
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	return doc
}

// Past 64 parameters the ones this library reads are still read, with no
// warning (the others are not used); a piece numbered above 999 is
// reported.
func TestManyParameters(t *testing.T) {
	var junk strings.Builder
	for i := range 70 {
		fmt.Fprintf(&junk, "; x%d=%d", i, i)
	}
	msg := "From: a@example.com\nSubject: params\nContent-Type: multipart/mixed" + junk.String() + "; boundary=\"b\"\n\n" +
		"--b\nContent-Type: text/plain" + junk.String() + "; charset=iso-8859-1\n\ncaf\xe9\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment" + junk.String() + "; filename=\"a.pdf\"; name*1000=\"x\"\n\n%PDF\n" +
		"--b--\n"
	var got []seen
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(&got)})
	p := &doc.Parts[0]
	equal(t, "blocks", texts(p), []string{"heading: params", "paragraph: From: a@example.com\nAttachments: a.pdf", "paragraph: café"})
	if p.Has(gofastcore.WarnInputRepaired) {
		t.Errorf("repaired: %+v", p.Warnings)
	}
	one(t, p, gofastcore.WarnLimitExceeded, "above 999", "(1 piece)")
	if len(p.Warnings) != 1 {
		t.Fatalf("warnings %+v", p.Warnings)
	}
}

// Encoded words left undecoded by a bound are reported.
func TestLongEncodedWords(t *testing.T) {
	word := "=?utf-8?q?" + strings.Repeat("a", 5000) + "?="
	label := "=?" + strings.Repeat("x", 120) + "?q?=E9?="
	msg := "From: a@example.com\nSubject: " + word + " " + word + "\nX-Label: " + label + "\n\nBody.\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	ws := wordWarnings(p)
	if len(ws) != 2 || !strings.Contains(ws[0].Message, "within 4096 bytes") || !strings.Contains(ws[0].Message, "(2 words)") ||
		!strings.Contains(ws[1].Message, "longer than 100 bytes") || !strings.Contains(ws[1].Message, "(1 word)") {
		t.Fatalf("warnings %+v", p.Warnings)
	}
	if !strings.Contains(doc.Metadata.Title, word) {
		t.Errorf("the long word is not kept as written")
	}
}

// A mailbox "From " line cut in the headers note is reported.
func TestLongEnvelope(t *testing.T) {
	box := "From " + strings.Repeat("e", 2000) + " Tue Mar  3 10:00:00 2026\nFrom: a@example.com\nSubject: one\n\nBody.\n\n" +
		"From b@example.com Tue Mar  3 11:00:00 2026\nFrom: b@example.com\nSubject: two\n\nBody.\n"
	doc := extract(t, box, nil)
	if len(doc.Parts) != 2 {
		t.Fatalf("%d parts", len(doc.Parts))
	}
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "(2025 bytes)", "cut to its first 1024 bytes")
	if len(doc.Parts[1].Warnings) != 0 {
		t.Errorf("second message: %+v", doc.Parts[1].Warnings)
	}
}

// An image description cut to its bound is reported.
func TestLongImageDescription(t *testing.T) {
	msg := "From: a@example.com\nSubject: img\nContent-Type: multipart/mixed; boundary=b\n\n" +
		"--b\nContent-Type: image/gif\nContent-Description: " + strings.Repeat("d", 5000) + "\n\nGIF89a\n" +
		"--b\nContent-Type: image/gif\nContent-Description: short\n\nGIF89a\n--b--\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	one(t, p, gofastcore.WarnLimitExceeded, "longer than 4096 bytes", "(1 description)")
}

// Where the text budget ends at the list of attachments, the list is
// left out with limit.exceeded, as wherever else the budget ends.
func TestAttachmentsLineBudget(t *testing.T) {
	msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=\"a-long-attachment-name.pdf\"\n\n%PDF\n--b--\n"
	cut := 0
	for budget := int64(1); budget < 2000; budget++ {
		doc := extract(t, msg, &gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: budget}})
		p := &doc.Parts[0]
		listed := false
		for _, b := range p.Blocks {
			listed = listed || strings.Contains(b.Text, "Attachments:")
		}
		if !listed && !p.Has(gofastcore.WarnLimitExceeded) {
			t.Fatalf("budget %d: no list of attachments and no warning: %q", budget, texts(p))
		}
		if !listed && len(p.Blocks) == 3 {
			cut++ // every block written, only the list left out
		}
	}
	if cut == 0 {
		t.Fatal("no budget ends at the list of attachments")
	}
}

// The fixed-length properties past the 65536th entry of a property
// stream are reported.
func TestMsgManyPropertyEntries(t *testing.T) {
	props := []msgtest.Prop{{ID: 0x0037, Value: "entries"}}
	for i := range 65600 {
		props = append(props, msgtest.Prop{ID: uint16(0x8000 + i%0x7000), Value: int32(i)})
	}
	data := msgtest.Build(msgtest.Msg{Props: props})
	doc := extractBytes(t, data, nil)
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "more than 65536 entries", "(65 entries in all)")
}

// The transport headers of an Outlook message cut by a bound are
// reported as those of a message are.
func TestMsgTransportHeaderLimits(t *testing.T) {
	var h strings.Builder
	for i := range 10_010 {
		fmt.Fprintf(&h, "X-H%d: %d\r\n", i, i)
	}
	data := msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "transport"}, {ID: 0x007D, Value: h.String()}}})
	doc := extractBytes(t, data, nil)
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "more than 10000 fields")

	e := &gofastemail.Extractor{MaxHeaderBytes: 1000}
	doc, err := e.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "longer than 1000 bytes")
}

// Warnings that can be given for many values come once per part, with a
// count and the first values; given once, the message is as before.
func TestWarningsGrouped(t *testing.T) {
	subject := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "=?zz-%d?q?=E9?= ", i)
		}
		return b.String()
	}
	doc := extract(t, "From: a@example.com\nSubject: "+subject(1)+"\n\nBody.\n", nil)
	one(t, &doc.Parts[0], gofastcore.WarnTextUnmappedGlyphs, `character set "zz-0" is not decoded; bytes outside ASCII are U+FFFD`)

	doc = extract(t, "From: a@example.com\nSubject: "+subject(20)+subject(20)+"\nX-Bad: =?utf-8?q?=FF?= =?iso-2022-jp?q?=FF?=\n\nBody.\n", nil)
	p := &doc.Parts[0]
	// One warning per part for the code (core's README), naming each kind.
	ws := warnings(p, gofastcore.WarnTextUnmappedGlyphs)
	if len(ws) != 1 || ws[0].Message != `(1) 20 character sets are not decoded ("zz-0", "zz-1", "zz-2", "zz-3", "zz-4", "zz-5", "zz-6", "zz-7" and 12 more); bytes outside ASCII in them are U+FFFD; (2) bytes not valid in 2 character sets ("utf-8", "iso-2022-jp")` {
		t.Fatalf("warnings %+v", p.Warnings)
	}

	// Past the bound on distinct values counted.
	doc = extract(t, "From: a@example.com\nSubject: "+subject(10_050)+"\n\nBody.\n", nil)
	one(t, &doc.Parts[0], gofastcore.WarnTextUnmappedGlyphs, "more than 10000 character sets", `"zz-7" and others`)

	// Transfer encodings, boundaries, external bodies, alternatives.
	msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n"
	for _, cte := range []string{"x-one", "x-two", "x-one", "x-three"} {
		msg += "--b\nContent-Type: application/pdf\nContent-Transfer-Encoding: " + cte + "\nContent-Disposition: attachment\n\n%PDF\n"
	}
	for _, mt := range []string{"multipart/mixed", "multipart/related", "multipart/mixed"} {
		msg += "--b\nContent-Type: " + mt + "\n\nno boundary\n"
	}
	for _, u := range []string{"http://example.com/1", "http://example.com/2", "http://example.com/1"} {
		msg += "--b\nContent-Type: message/external-body; access-type=URL; URL=\"" + u + "\"\n\nContent-Type: application/octet-stream\n\n"
	}
	for _, kinds := range [][]string{{"text/plain", "text/html"}, {"text/html", "text/enriched"}, {"text/plain", "text/html"}} {
		msg += "--b\nContent-Type: multipart/alternative; boundary=a\n\n"
		for _, k := range kinds {
			msg += "--a\nContent-Type: " + k + "\n\nalt\n"
		}
		msg += "--a--\n"
	}
	msg += "--b--\n"
	doc = extract(t, msg, &gofastcore.Options{Child: dispatcher(new([]seen))})
	p = &doc.Parts[0]
	if w := one(t, p, gofastcore.WarnInputRepaired); w.Message != `(1) 3 transfer encodings that are not base64, quoted-printable, 7bit, 8bit or binary ("x-one", "x-two", "x-three"); the bytes are taken as they are; `+
		`(2) bodies of 2 media types with no boundary ("multipart/mixed", "multipart/related"); read as text` || w.Severity != gofastcore.SeverityWarning {
		t.Errorf("repairs: %+v", w)
	}
	if w := one(t, p, gofastcore.WarnInputExternalReference); w.Message != `3 references to files or addresses outside the document (parts whose content is outside the message: "http://example.com/1" (access type "URL"); "http://example.com/2" (access type "URL")); nothing was fetched` {
		t.Errorf("external bodies: %q", w.Message)
	}
	one(t, p, gofastemail.WarnAlternatives, "2 sets of alternative bodies of different kinds: (text/plain, text/html); (text/html, text/enriched);")
	if len(p.Warnings) != 3 {
		t.Errorf("warnings %+v", p.Warnings)
	}

	// Attachments of an Outlook message that refer to files outside it.
	var atts []msgtest.Attachment
	for _, path := range []string{`C:\a.doc`, `C:\b.doc`, `C:\a.doc`} {
		atts = append(atts, msgtest.Attachment{Props: []msgtest.Prop{{ID: 0x3705, Value: int32(4)}, {ID: 0x370D, Value: path}}})
	}
	doc = extractBytes(t, msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "refs"}}, Attachments: atts}), nil)
	if w := one(t, &doc.Parts[0], gofastcore.WarnInputExternalReference); w.Message != `3 references to files or addresses outside the document (attachments' paths: "C:\\a.doc"; "C:\\b.doc"); nothing was fetched` {
		t.Errorf("attachment paths: %q", w.Message)
	}
	doc = extractBytes(t, msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "refs"}}, Attachments: atts[:1]}), nil)
	if w := one(t, &doc.Parts[0], gofastcore.WarnInputExternalReference); w.Message != `1 reference to a file or address outside the document (an attachment's path: "C:\\a.doc"); nothing was fetched` {
		t.Errorf("one attachment path: %q", w.Message)
	}
}

// TestExternalReferenceMessage checks that input.external_reference is
// worded by core's ExternalReferenceMessage, as in every go-fast library,
// for one reference, several, and more than are counted.
func TestExternalReferenceMessage(t *testing.T) {
	body := func(urls ...string) string {
		msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/mixed; boundary=b\n\n"
		for _, u := range urls {
			msg += "--b\nContent-Type: message/external-body; access-type=URL; URL=\"" + u + "\"\n\nContent-Type: text/plain\n\n"
		}
		return msg + "--b--\n"
	}
	msg := func(src string) string {
		doc := extract(t, src, &gofastcore.Options{Child: dispatcher(new([]seen))})
		return one(t, &doc.Parts[0], gofastcore.WarnInputExternalReference).Message
	}
	if got, want := msg(body("http://example.com/1")), gofastcore.ExternalReferenceMessage(1, `a part whose content is outside the message, access type "URL": "http://example.com/1"`); got != want {
		t.Errorf("one:\n got %q\nwant %q", got, want)
	}
	if testing.Short() {
		return
	}
	// Many places: a card file of 10,050 photos given by a URI, each
	// counted (no bound is needed: the count is a number), the first
	// eight named.
	var b strings.Builder
	for i := range 10_050 {
		fmt.Fprintf(&b, "BEGIN:VCARD\r\nVERSION:4.0\r\nFN:N%d\r\nPHOTO:http://example.com/%d.jpg\r\nEND:VCARD\r\n", i, i)
	}
	doc := extract(t, b.String(), nil)
	got := one(t, &doc.Parts[0], gofastcore.WarnInputExternalReference).Message
	if want := `10050 references to files or addresses outside the document (properties given by a URI: PHOTO "http://example.com/0.jpg"; `; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, ` and others); nothing was fetched`) {
		t.Errorf("many: %q", got)
	}
}

// An encoded word in the message's own Content-Description is counted
// once, though the header is read both as a field and as the part's.
func TestTopLevelDescriptionCountedOnce(t *testing.T) {
	word := "=?utf-8?q?" + strings.Repeat("a", 5000) + "?="
	doc := extract(t, "From: a@example.com\nContent-Type: image/gif\nContent-Description: "+word+"\n\nGIF89a\n", nil)
	n := 0
	for _, w := range warnings(&doc.Parts[0], gofastcore.WarnLimitExceeded) {
		if strings.HasPrefix(w.Message, "encoded words") {
			n++
			if !strings.Contains(w.Message, "(1 word)") {
				t.Errorf("message %q", w.Message)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d warnings of encoded words: %+v", n, doc.Parts[0].Warnings)
	}
}

// A long encoded word in a message's own Content-Type, outside the
// parameters read (in the media type, in a parameter past the 64th that
// is not used), is counted; one in a parameter read is counted once.
func TestTopLevelContentTypeWords(t *testing.T) {
	word := "=?utf-8?q?" + strings.Repeat("a", 5000) + "?="
	var junk strings.Builder
	for i := range 70 {
		fmt.Fprintf(&junk, "; x%d=%d", i, i)
	}
	for _, c := range []struct{ header, want string }{
		{"Content-Type: text/plain" + junk.String() + "; y=" + word, "(1 word)"},
		{"Content-Type: " + word, "(1 word)"},
		{"Content-Type: text/plain; name=\"" + word + "\"", "(1 word)"},
		{"Content-Type: text/plain; name=\"" + word + "\"\nContent-Disposition: attachment; filename=" + word, "(2 words)"},
	} {
		doc := extract(t, "From: a@example.com\n"+c.header+"\n\nBody.\n", &gofastcore.Options{Child: dispatcher(new([]seen))})
		var ws []string
		for _, w := range warnings(&doc.Parts[0], gofastcore.WarnLimitExceeded) {
			if strings.HasPrefix(w.Message, "encoded words that do not end") {
				ws = append(ws, w.Message)
			}
		}
		if len(ws) != 1 || !strings.Contains(ws[0], c.want) {
			t.Errorf("%.40q: %q, want %s", c.header, ws, c.want)
		}
	}
}

// A "\r" that ends a buffer's worth of a long "From " line is one of its
// bytes, unless the "\n" of the line's break follows it.
func TestLongEnvelopeCarriageReturn(t *testing.T) {
	e := strings.Repeat("e", 64<<10-6) // with "From ", the buffer ends after the next byte
	for _, c := range []struct {
		line string // as written, with its break
		n    int
	}{
		{e + "\r" + strings.Repeat("f", 10) + "\n", len(e) + 11},
		{e + "\r\n", len(e)},          // the break split between buffers
		{e + "\r\r\n", len(e)},        // as a whole line's trailing "\r"s are
		{e + "\r\rx\r\n", len(e) + 3}, // held back, then counted
	} {
		doc := extract(t, "From "+c.line+"From: a@example.com\nSubject: one\n\nBody.\n", nil)
		one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, fmt.Sprintf("(%d bytes)", c.n))
	}
}

// A long run with "=?" all through it and no end is one cut word per
// bound of text, not one per "=?", and is kept as written.
func TestLongRunOfWordStarts(t *testing.T) {
	subject := strings.Repeat("=?a?b?a", 2000)
	doc := extract(t, "From: a@example.com\nSubject: "+subject+"\n\nBody.\n", nil)
	if ws := wordWarnings(&doc.Parts[0]); len(ws) != 1 || !strings.Contains(ws[0].Message, "(3 words)") {
		t.Errorf("warnings %+v", ws)
	}
	if doc.Metadata.Title != subject {
		t.Errorf("the subject is not kept as written")
	}
}

// Only whole property entries past the bound are counted.
func TestMsgPropertyEntriesWhole(t *testing.T) {
	for _, c := range []struct {
		extra int
		want  string
	}{{8, ""}, {24, "(1 entry in all)"}} {
		props := make([]byte, 32+16*65536+c.extra)
		data := msgtest.Compound(map[string][]byte{"__properties_version1.0": props})
		doc := extractBytes(t, data, nil)
		ws := warnings(&doc.Parts[0], gofastcore.WarnLimitExceeded)
		switch {
		case c.want == "" && len(ws) != 0:
			t.Errorf("%d bytes past: %+v", c.extra, ws)
		case c.want != "":
			one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, c.want)
		}
	}
}

// A "From " line is cut, and its length given, in its bytes, also when
// they are not valid UTF-8 and when the line is longer than the buffer it
// is read with.
func TestLongEnvelopeBytes(t *testing.T) {
	for _, c := range []struct {
		line string
		want string
	}{
		{strings.Repeat("\xffa", 400), ""}, // 800 bytes: not cut
		{strings.Repeat("\xffa", 600), "(1200 bytes)"},
		{strings.Repeat("\xff", 70_000), "(70000 bytes)"},
	} {
		doc := extract(t, "From "+c.line+"\nFrom: a@example.com\nSubject: one\n\nBody.\n", nil)
		p := &doc.Parts[0]
		if c.want == "" {
			if len(p.Warnings) != 0 {
				t.Errorf("%d bytes: %+v", len(c.line), p.Warnings)
			}
			continue
		}
		one(t, p, gofastcore.WarnLimitExceeded, c.want, "cut to its first 1024 bytes")
	}
}

// The values of a grouped warning come in the order the header gives
// them, the same on every run.
func TestGroupedOrderStable(t *testing.T) {
	msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; a*=x-one''%E9; b*=x-two''%E9; c*=x-three''%E9; d*=x-four''%E9; e=\"=?x-five?q?=E9?=\"\n\n%PDF\n--b--\n"
	var first string
	for i := range 20 {
		doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(new([]seen))})
		w := one(t, &doc.Parts[0], gofastcore.WarnTextUnmappedGlyphs)
		if i == 0 {
			first = w.Message
			if !strings.Contains(first, `("x-five", "x-one", "x-two", "x-three", "x-four")`) {
				t.Fatalf("message %q", first)
			}
		} else if w.Message != first {
			t.Fatalf("run %d: %q, run 0: %q", i, w.Message, first)
		}
	}
}

// After a word cut by the bound, a word that begins within the bound is
// still decoded.
func TestWordAfterCutWord(t *testing.T) {
	subject := "=?x?q?" + strings.Repeat("a", 4090) + "=?utf-8?q?h=C3=A9llo?="
	doc := extract(t, "From: a@example.com\nSubject: "+subject+"\n\nBody.\n", nil)
	if !strings.HasSuffix(doc.Metadata.Title, "aaaahéllo") {
		t.Errorf("title ends %q", doc.Metadata.Title[len(doc.Metadata.Title)-20:])
	}
	if ws := wordWarnings(&doc.Parts[0]); len(ws) != 1 || !strings.Contains(ws[0].Message, "(1 word)") {
		t.Errorf("warnings %+v", ws)
	}
}

// Pieces numbered above 999 are counted only for parameters that are
// read.
func TestPiecesOfUnusedParameters(t *testing.T) {
	msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=a.pdf; x*1000=1\n\n%PDF\n--b--\n"
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(new([]seen))})
	if p := &doc.Parts[0]; p.Has(gofastcore.WarnLimitExceeded) {
		t.Errorf("warnings %+v", p.Warnings)
	}
}

// Values cut for the message are told apart by the whole value.
func TestGroupedOnWholeValue(t *testing.T) {
	prefix := strings.Repeat("x", 70)
	doc := extract(t, "From: a@example.com\nSubject: =?"+prefix+"1?q?=E9?= =?"+prefix+"2?q?=E9?=\n\nBody.\n", nil)
	one(t, &doc.Parts[0], gofastcore.WarnTextUnmappedGlyphs, "2 character sets are not decoded")
}

// Properties read to the message limit are one warning for the part.
func TestMsgLongPropertiesGrouped(t *testing.T) {
	data := msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
		{ID: 0x0037, Value: strings.Repeat("s", 300)},
		{ID: 0x1000, Value: strings.Repeat("b", 400)},
	}})
	e := &gofastemail.Extractor{MaxMessageBytes: 200}
	doc, err := e.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "2 properties longer than 200 bytes are read to that length (602 bytes; 802 bytes)")
}

// A shared code is raised once per part (core's README): repairs of
// several kinds are one input.repaired, numbered, at the highest of
// their severities.
func TestRepairsOnce(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: multipart/related\n\nx\n--b\n\ny\n"
	doc := extract(t, msg, nil)
	w := one(t, &doc.Parts[0], gofastcore.WarnInputRepaired,
		"(1) multipart/mixed body with no closing boundary; the last part runs to its end; (2) multipart/related body with no boundary; read as text")
	if w.Severity != gofastcore.SeverityWarning {
		t.Errorf("severity %v", w.Severity)
	}
}
