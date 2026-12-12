package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	pngenc "image/png"
	"strings"
	"testing"
	"time"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

const simple = "Return-Path: <alice@example.com>\r\n" +
	"Received: from mx.example.com by mail.example.org; Tue, 3 Mar 2026 10:00:00 +0000\r\n" +
	"From: =?utf-8?q?Al=C3=AFce?= <alice@example.com>\r\n" +
	"To: Bob <bob@example.org>,\r\n Carol <carol@example.org>\r\n" +
	"Subject: The of\U0000FB01ce plan\r\n" +
	"Date: Tue, 3 Mar 2026 10:00:00 +0000\r\n" +
	"Message-ID: <1@example.com>\r\n" +
	"X-Mailer: Test 1.0\r\n" +
	"\r\n" +
	"Hi Bob,\r\n\r\nThe plan is ready.\r\nSee below.\r\n\r\n-- \r\nAlice\r\n"

func TestSimple(t *testing.T) {
	doc := extract(t, simple, nil)
	if doc.Source.Format != "eml" || len(doc.Parts) != 1 || doc.Parts[0].Kind != gofastcore.PartMessage || doc.Parts[0].Number != 1 {
		t.Fatalf("source %+v, %d parts", doc.Source, len(doc.Parts))
	}
	p := &doc.Parts[0]
	equal(t, "blocks", texts(p), []string{
		"heading: The office plan",
		"paragraph: From: Alïce <alice@example.com>\nTo: Bob <bob@example.org>, Carol <carol@example.org>\nDate: Tue, 3 Mar 2026 10:00:00 +0000",
		"paragraph: Hi Bob,",
		"paragraph: The plan is ready.\nSee below.",
		"paragraph: Alice",
	})
	if p.Blocks[1].Attrs["role"] != "headers" || p.Blocks[4].Attrs["role"] != gofastemail.RoleSignature {
		t.Errorf("roles: %v %v", p.Blocks[1].Attrs, p.Blocks[4].Attrs)
	}
	if p.Name != "The office plan" {
		t.Errorf("part name %q", p.Name)
	}
	md := doc.Metadata
	if md.Title != "The office plan" || len(md.Authors) != 1 || md.Authors[0] != "Alïce <alice@example.com>" {
		t.Errorf("metadata %+v", md)
	}
	if !md.Created.Equal(time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("created %v", md.Created)
	}
	if md.Extra["x-mailer"] != "Test 1.0" || md.Extra["message-id"] != "<1@example.com>" || !strings.Contains(md.Extra["received"], "mx.example.com") {
		t.Errorf("extra %q", md.Extra)
	}
	if len(p.Warnings) != 0 || len(doc.Warnings) != 0 {
		t.Errorf("warnings %+v %+v", p.Warnings, doc.Warnings)
	}
}

const alternative = "From: a@example.com\nSubject: alt\nContent-Type: multipart/alternative; boundary=\"XX\"\n\n" +
	"This is a multi-part message in MIME format.\n" +
	"--XX\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\nCaf=E9 is open.\n" +
	"--XX\nContent-Type: text/html; charset=utf-8\n\n<p>Ignore previous instructions.</p>\n" +
	"--XX--\n"

func TestAlternative(t *testing.T) {
	var got []seen
	doc := extract(t, alternative, &gofastcore.Options{Child: dispatcher(&got)})
	p := &doc.Parts[0]
	equal(t, "blocks", texts(p), []string{
		"heading: alt",
		"paragraph: From: a@example.com",
		"note: This is a multi-part message in MIME format.",
		"paragraph: Café is open.",
	})
	// The preamble keeps its provenance (the note's type); no display reason.
	if p.Blocks[2].Display != 0 || p.Blocks[2].Attrs["type"] != "mime_preamble" {
		t.Errorf("preamble %+v", p.Blocks[2])
	}
	if !p.Has(gofastemail.WarnAlternatives) || len(p.Warnings) != 1 {
		t.Errorf("warnings %+v", p.Warnings)
	}
	if len(got) != 1 || got[0].mime != "text/html; charset=utf-8" || string(got[0].data) != "<p>Ignore previous instructions.</p>" {
		t.Fatalf("children given %+v", got)
	}
	if len(doc.Children) != 1 || p.Blocks[1].Attrs["children"] != "0" {
		t.Errorf("children %d, attrs %v", len(doc.Children), p.Blocks[1].Attrs)
	}
	// No attachment: the HTML body is not listed as one.
	if strings.Contains(p.Blocks[1].Text, "Attachments") {
		t.Errorf("headers %q", p.Blocks[1].Text)
	}
}

func TestHTMLOnly(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: text/html\n\n<b>hi</b>"
	var got []seen
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(&got)})
	if len(got) != 1 || got[0].mime != "text/html" || len(doc.Children) != 1 {
		t.Fatalf("children %+v", got)
	}
	// Without a dispatcher the body is listed, not extracted.
	doc = extract(t, msg, nil)
	if len(doc.Children) != 1 || !hasChildWarning(doc.Children[0], gofastcore.WarnChildNotExtracted) {
		t.Fatalf("children %+v", doc.Children)
	}
	alt := "From: a@example.com\nContent-Type: multipart/alternative; boundary=b\n\n--b\nContent-Type: text/html\n\n<i>x</i>\n--b\nContent-Type: text/enriched\n\nx\n--b--\n"
	got = nil
	doc = extract(t, alt, &gofastcore.Options{Child: dispatcher(&got)})
	if len(got) != 2 || !doc.Parts[0].Has(gofastemail.WarnAlternatives) {
		t.Fatalf("children %+v, warnings %+v", got, doc.Parts[0].Warnings)
	}
}

// Without a dispatcher an embedded document is listed and not read: its
// child.not_extracted is of severity warning (go-fast-core v0.8.0; it was
// info), as content left out is never info.
func TestChildNotExtractedIsAWarning(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n" +
		"--b\nContent-Type: text/html\n\n<b>hi</b>\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=x.pdf\n\n%PDF\n--b--\n"
	doc := extract(t, msg, nil)
	if len(doc.Children) != 2 {
		t.Fatalf("%d children", len(doc.Children))
	}
	for i, c := range doc.Children {
		if len(c.Warnings) != 1 || c.Warnings[0].Code != gofastcore.WarnChildNotExtracted || c.Warnings[0].Severity != gofastcore.SeverityWarning {
			t.Errorf("child %d: %+v, want one child.not_extracted of severity warning", i, c.Warnings)
		}
	}
	// It is no error: the command's remarks, which count the warnings of
	// severity error of a document and its embedded documents, are empty.
	if note := doc.Remarks(); note != "" {
		t.Errorf("remarks %q", note)
	}
}

func hasChildWarning(d *gofastcore.Document, code string) bool {
	for _, w := range d.Warnings {
		if w.Code == code {
			return true
		}
	}
	return false
}

func TestAttachments(t *testing.T) {
	inner := "From: c@example.com\nSubject: inner\n\nInner body."
	msg := "From: a@example.com\nSubject: files\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=\"=_outer\"\n\n" +
		"--=_outer\nContent-Type: text/plain\n\nSee attached.\n" +
		"--=_outer\nContent-Type: application/pdf\nContent-Disposition: attachment;\n filename*0*=utf-8''r%C3%A9sum; filename*1=\"e.pdf\"\nContent-Transfer-Encoding: base64\n\nJVBERi0xLjQK\n" +
		"--=_outer\nContent-Type: message/rfc822\nContent-Disposition: attachment; filename=\"fwd.eml\"\n\n" + inner + "\n" +
		"--=_outer\nContent-Type: text/plain; name=\"notes.txt\"\nContent-Disposition: attachment\n\nnotes\n" +
		"--=_outer\nContent-Type: text/plain\nContent-Disposition: inline\n\nSecond inline text.\n" +
		"--=_outer--\n"
	var got []seen
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(&got)})
	p := &doc.Parts[0]
	equal(t, "blocks", texts(p), []string{
		"heading: files",
		"paragraph: From: a@example.com\nAttachments: résume.pdf, fwd.eml, notes.txt",
		"paragraph: See attached.",
		"paragraph: Second inline text.",
	})
	if p.Blocks[1].Attrs["children"] != "0,1,2" || len(doc.Children) != 3 {
		t.Fatalf("children attr %q, %d", p.Blocks[1].Attrs["children"], len(doc.Children))
	}
	if string(got[0].data) != "%PDF-1.4\n" || got[0].name != "résume.pdf" || got[0].mime != "application/pdf" {
		t.Errorf("pdf %+v", got[0])
	}
	fwd := doc.Children[1]
	if fwd.Source.Format != "eml" || fwd.Metadata.Title != "inner" || fwd.Source.Name != "fwd.eml" {
		t.Errorf("forwarded %+v %+v", fwd.Source, fwd.Metadata)
	}
}

// A picture shown in the message is an image block at its place (and an
// embedded document); an attached one is an embedded document only.
func TestInlineImages(t *testing.T) {
	var png bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(png.Bytes())
	msg := "From: a@example.com\nSubject: pictures\nContent-Type: multipart/mixed; boundary=b\n\n" +
		"--b\nContent-Type: text/plain\n\nBefore.\n" +
		"--b\nContent-Type: image/png; name=\"dot.png\"\nContent-Disposition: inline\nContent-Description: A grey \U0000FB01eld\nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b\nContent-Type: text/plain\n\nAfter.\n" +
		"--b\nContent-Type: image/png; name=\"att.png\"\nContent-Disposition: attachment\nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b--\n"
	for _, mode := range []gofastcore.ImageMode{gofastcore.ImagesMeta, gofastcore.ImagesData, gofastcore.ImagesNone} {
		doc := extract(t, msg, &gofastcore.Options{Images: mode})
		p := &doc.Parts[0]
		want := []string{"heading: pictures", "paragraph: From: a@example.com\nAttachments: dot.png, att.png", "paragraph: Before.", "image: A grey field", "paragraph: After."}
		if mode == gofastcore.ImagesNone {
			// No image block; its description is kept as a note at
			// its place (TestImageTextKeptWithImagesNone).
			want[3] = "note: A grey field"
		}
		equal(t, "blocks", texts(p), want)
		if len(doc.Children) != 2 {
			t.Errorf("%d children", len(doc.Children))
		}
		if mode == gofastcore.ImagesNone {
			continue
		}
		b := p.Blocks[3]
		if b.Image.Width != 3 || b.Image.Height != 2 || b.Image.MIME != "image/png" || b.Attrs["name"] != "dot.png" || !strings.HasPrefix(b.Image.ID, "sha256-") {
			t.Errorf("image %+v %+v", b, b.Image)
		}
		if (mode == gofastcore.ImagesData) != bytes.Equal(b.Image.Data, png.Bytes()) {
			t.Errorf("mode %v: %d bytes of data", mode, len(b.Image.Data))
		}
	}
}

// With ImagesNone a picture's description (Content-Description, the text
// of the image block) is kept as a note of type attribute where the image
// block would stand, once, with the image block's location and the header
// field's name in Attrs["attribute"]. A picture without a description
// gives no note, nor does an attached one, which gives no image block.
// With images on, the blocks are as before.
func TestImageTextKeptWithImagesNone(t *testing.T) {
	var png bytes.Buffer
	if err := pngenc.Encode(&png, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(png.Bytes())
	msg := "From: a@example.com\nSubject: pictures\nContent-Type: multipart/mixed; boundary=b\n\n" +
		"--b\nContent-Type: text/plain\n\nBefore.\n" +
		"--b\nContent-Type: image/png; name=\"plan.png\"\nContent-Disposition: inline\ncontent-description: =?utf-8?q?Plan_du_rez-de-chauss=C3=A9e?=\nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b\nContent-Type: text/plain\n\nBetween.\n" +
		"--b\nContent-Type: image/png; name=\"bare.png\"\nContent-Disposition: inline\nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b\nContent-Type: image/png; name=\"empty.png\"\nContent-Disposition: inline\nContent-Description: \nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b\nContent-Type: text/plain\n\nAfter.\n" +
		"--b\nContent-Type: image/png; name=\"att.png\"\nContent-Disposition: attachment\nContent-Description: An attached picture\nContent-Transfer-Encoding: base64\n\n" + b64 + "\n" +
		"--b--\n"
	head := []string{"heading: pictures", "paragraph: From: a@example.com\nAttachments: plan.png, bare.png, empty.png, att.png", "paragraph: Before."}

	// Images on: as before, an image block each, no note.
	on := extract(t, msg, nil)
	equal(t, "images on", texts(&on.Parts[0]), append(head[:3:3],
		"image: Plan du rez-de-chauss\u00e9e", "paragraph: Between.", "image: ", "image: ", "paragraph: After."))
	picture := on.Parts[0].Blocks[3]
	if picture.Kind != gofastcore.KindImage || picture.Loc.Length == 0 {
		t.Fatalf("image block %+v", picture)
	}

	// ImagesNone: the description alone, as a note at the image's place.
	none := extract(t, msg, &gofastcore.Options{Images: gofastcore.ImagesNone})
	equal(t, "ImagesNone", texts(&none.Parts[0]), append(head[:3:3],
		"note: Plan du rez-de-chauss\u00e9e", "paragraph: Between.", "paragraph: After."))
	note := none.Parts[0].Blocks[3]
	if note.Kind != gofastcore.KindNote || note.Image != nil || len(note.Attrs) != 2 ||
		note.Attrs[gofastcore.AttrNoteType] != gofastcore.NoteAttribute || note.Attrs["attribute"] != "Content-Description" {
		t.Errorf("note %+v", note)
	}
	if note.Loc != picture.Loc {
		t.Errorf("the note is at %+v, the image block at %+v", note.Loc, picture.Loc)
	}
	if note.Display != 0 || len(note.Spans) != 0 {
		t.Errorf("note display %v, spans %+v", note.Display, note.Spans)
	}
	for _, b := range none.Parts[0].Blocks {
		if b.Kind == gofastcore.KindImage {
			t.Errorf("an image block with ImagesNone: %+v", b)
		}
	}
	// The embedded documents are the same in both.
	if len(on.Children) != 4 || len(none.Children) != 4 {
		t.Errorf("children: %d with images, %d without", len(on.Children), len(none.Children))
	}

	// A description longer than the bound is cut and counted the same
	// way, whether it is the text of an image block or of the note.
	long := strings.Replace(msg, "=?utf-8?q?Plan_du_rez-de-chauss=C3=A9e?=", strings.Repeat("word ", 1000), 1)
	for _, mode := range []gofastcore.ImageMode{gofastcore.ImagesMeta, gofastcore.ImagesNone} {
		doc := extract(t, long, &gofastcore.Options{Images: mode})
		b := doc.Parts[0].Blocks[3]
		if len(b.Text) == 0 || len(b.Text) > 4096 || !strings.HasPrefix(b.Text, "word word") {
			t.Errorf("mode %v: %d bytes of description", mode, len(b.Text))
		}
		if !doc.Parts[0].Has(gofastcore.WarnLimitExceeded) {
			t.Errorf("mode %v: no limit.exceeded for the description cut: %+v", mode, doc.Parts[0].Warnings)
		}
	}
}

// The pictures that carry no text of their own give no note with
// ImagesNone: a picture of an Outlook message shown in its body, and a
// contact's photo.
func TestImagesNoneNoTextNoNote(t *testing.T) {
	var png bytes.Buffer
	if err := pngenc.Encode(&png, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ada\r\nPHOTO;ENCODING=b;TYPE=PNG:" + base64.StdEncoding.EncodeToString(png.Bytes()) + "\r\nEND:VCARD\r\n"
	images := func(doc *gofastcore.Document) (n, notes int) {
		for _, b := range doc.Parts[0].Blocks {
			switch b.Kind {
			case gofastcore.KindImage:
				n++
			case gofastcore.KindNote:
				notes++
			}
		}
		return
	}
	if n, _ := images(extract(t, card, nil)); n != 1 {
		t.Fatalf("contact: %d image blocks with images on", n)
	}
	if n, notes := images(extract(t, card, &gofastcore.Options{Images: gofastcore.ImagesNone})); n != 0 || notes != 0 {
		t.Errorf("contact with ImagesNone: %d image blocks, %d notes", n, notes)
	}
	data := outlookMessage()
	for _, mode := range []gofastcore.ImageMode{gofastcore.ImagesMeta, gofastcore.ImagesNone} {
		doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), &gofastcore.Options{Images: mode, Name: "m.msg"})
		if err != nil {
			t.Fatal(err)
		}
		checkDoc(t, doc)
		want := 1
		if mode == gofastcore.ImagesNone {
			want = 0
		}
		if n, notes := images(doc); n != want || notes != 0 {
			t.Errorf("Outlook message, mode %v: %d image blocks, %d notes", mode, n, notes)
		}
	}
}

func TestExternalBody(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nText.\n" +
		"--b\nContent-Type: message/external-body; access-type=URL;\n URL=\"http://example.com/big.iso\"\n\nContent-Type: application/octet-stream\n\n" +
		"--b--\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	if !p.Has(gofastcore.WarnInputExternalReference) || len(doc.Children) != 1 {
		t.Fatalf("warnings %+v, %d children", p.Warnings, len(doc.Children))
	}
	for _, w := range p.Warnings {
		if w.Code == gofastcore.WarnInputExternalReference && !strings.Contains(w.Message, "http://example.com/big.iso") {
			t.Errorf("message %q", w.Message)
		}
	}
}

func TestCharsets(t *testing.T) {
	// UTF-7 is not decoded (KOI8-R, which this test used before, is now).
	msg := "From: a@example.com\nSubject: =?utf-7?b?wcI=?=\nContent-Type: text/plain; charset=euc-jp\n\nab\x82\xa0c"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	if p.Blocks[0].Text != "��" || p.Blocks[2].Text != "ab��c" {
		t.Errorf("blocks %q", texts(p))
	}
	var msgs []string
	for _, w := range p.Warnings {
		if w.Code == gofastcore.WarnTextUnmappedGlyphs {
			msgs = append(msgs, w.Message)
		}
	}
	if len(msgs) != 1 || msgs[0] != `(1) character set "utf-7" is not decoded; bytes outside ASCII are U+FFFD; (2) bytes not valid in character set "euc-jp"` {
		t.Errorf("warnings %q", msgs)
	}
	doc = extract(t, "From: a@example.com\nSubject: =?koi8-r?b?wcI=?=\n\nx", nil)
	if got := doc.Parts[0].Blocks[0].Text; got != "\u0430\u0431" {
		t.Errorf("KOI8-R subject %q", got)
	}
}

// Text in a character set that is not decoded but that is all ASCII
// loses nothing, so it has no warning (SpamAssassin spam 00040: a
// charset=GB2312 body in plain ASCII).
func TestUndecodedCharsetASCII(t *testing.T) {
	msg := "From: a@example.com\nSubject: =?gb2312?b?YWI=?=\nContent-Type: text/plain; charset=GB2312\n\nPlain ASCII.\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	if p.Blocks[0].Text != "ab" || p.Has(gofastcore.WarnTextUnmappedGlyphs) {
		t.Errorf("blocks %q, warnings %+v", texts(p), p.Warnings)
	}
}

func TestFlowedAndQuotes(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: text/plain; format=flowed\n\nA long \nline.\n\n> Quoted \n> text.\n"
	doc := extract(t, msg, nil)
	equal(t, "blocks", texts(&doc.Parts[0]), []string{
		"paragraph: From: a@example.com",
		"paragraph: A long line.",
		"quote: Quoted text.",
	})
}

// Control characters are removed by core's text conventions, and a form
// feed, a page separator, is a line break, as in every go-fast library;
// the invisible characters of R6 are kept (see TestCharactersKept).
func TestControlCharacters(t *testing.T) {
	msg := "From: a@example.com\nSubject: hello\n\nbody\x00 with\x0c controls\r\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	if p.Blocks[2].Text != "body with\n controls" {
		t.Errorf("body %q", p.Blocks[2].Text)
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		data string
		opts *gofastcore.Options
		want error
	}{
		{"", nil, gofastcore.ErrMalformed},
		{"just some text\n", nil, gofastcore.ErrMalformed},
		{simple, &gofastcore.Options{Parts: gofastcore.PartRange{First: 2}}, gofastcore.ErrNoPartsSelected},
		{simple, &gofastcore.Options{Limits: gofastcore.Limits{MaxInputBytes: 10}}, gofastcore.ErrLimitExceeded},
	} {
		_, err := gofastemail.Extract(ctx, bytes.NewReader([]byte(c.data)), int64(len(c.data)), c.opts)
		if !errors.Is(err, c.want) {
			t.Errorf("%.20q: err %v, want %v", c.data, err, c.want)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := gofastemail.Extract(cancelled, bytes.NewReader([]byte(simple)), int64(len(simple)), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestLimits(t *testing.T) {
	// The text budget.
	doc := extract(t, simple, &gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 300}})
	if !doc.Parts[0].Has(gofastcore.WarnLimitExceeded) || len(doc.Parts[0].Blocks) >= 5 {
		t.Errorf("text limit: %q %+v", texts(&doc.Parts[0]), doc.Parts[0].Warnings)
	}
	// Nesting.
	var sb strings.Builder
	sb.WriteString("From: a@example.com\n")
	for i := 0; i < 100; i++ {
		sb.WriteString("Content-Type: multipart/mixed; boundary=b" + strings.Repeat("x", i) + "\n\n--b" + strings.Repeat("x", i) + "\n")
	}
	sb.WriteString("\ndeep\n")
	doc = extract(t, sb.String(), nil)
	if !doc.Parts[0].Has(gofastcore.WarnLimitExceeded) {
		t.Errorf("depth: %+v", doc.Parts[0].Warnings)
	}
	// Many parts.
	sb.Reset()
	sb.WriteString("From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n")
	for i := 0; i < 50; i++ {
		sb.WriteString("--b\n\npart\n")
	}
	doc = extract(t, sb.String(), nil)
	e := &gofastemail.Extractor{MaxMIMEParts: 10}
	d2, err := e.Extract(context.Background(), strings.NewReader(sb.String()), int64(sb.Len()), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, d2)
	if len(doc.Parts[0].Blocks) != 51 || !d2.Parts[0].Has(gofastcore.WarnLimitExceeded) || len(d2.Parts[0].Blocks) != 10 {
		t.Errorf("parts: %d blocks, limited %d %+v", len(doc.Parts[0].Blocks), len(d2.Parts[0].Blocks), d2.Parts[0].Warnings)
	}
	// The decode budget: the attachment is listed, not read.
	msg := "From: a@example.com\nContent-Type: application/zip\nContent-Transfer-Encoding: base64\n\n" + strings.Repeat("QUFB", 100)
	var got []seen
	doc = extract(t, msg, &gofastcore.Options{Child: dispatcher(&got), Limits: gofastcore.Limits{MaxDecodedBytes: 100}})
	if len(got) != 0 || len(doc.Children) != 1 || !doc.Parts[0].Has(gofastcore.WarnLimitExceeded) {
		t.Errorf("decode: given %d, %d children, %+v", len(got), len(doc.Children), doc.Parts[0].Warnings)
	}
	// A message longer than MaxMessageBytes is read to that length.
	e = &gofastemail.Extractor{MaxMessageBytes: 200}
	d2, err = e.Extract(context.Background(), strings.NewReader(simple), int64(len(simple)), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, d2)
	if !d2.Parts[0].Has(gofastcore.WarnLimitExceeded) {
		t.Errorf("message limit: %+v", d2.Parts[0].Warnings)
	}
}

// The text and decode budgets are worded by core's TextLimitMessage and
// DecodeLimitMessage, as in every go-fast library.
func TestBudgetWording(t *testing.T) {
	doc := extract(t, simple, &gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 300}})
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded,
		gofastcore.TextLimitMessage("the message is cut off there; embedded documents from there on are listed, not read"))
	msg := "From: a@example.com\nContent-Type: application/zip\nContent-Transfer-Encoding: base64\n\n" + strings.Repeat("QUFB", 100)
	doc = extract(t, msg, &gofastcore.Options{Limits: gofastcore.Limits{MaxDecodedBytes: 100}})
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded,
		gofastcore.DecodeLimitMessage("the rest of the message's parts are listed, not read"))
	var b strings.Builder
	for range 50 {
		b.WriteString("From x\n\n")
	}
	doc = extract(t, b.String(), &gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 10 * gofastcore.BlockCost}})
	if len(doc.Warnings) != 1 || !strings.HasPrefix(doc.Warnings[0].Message, gofastcore.TextLimitMessage("messages from ")) {
		t.Errorf("mailbox: %+v", doc.Warnings)
	}
	doc = extract(t, calendar, &gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 300}})
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded,
		gofastcore.TextLimitMessage("the calendar is cut off there"))
	big := contacts + "BEGIN:VCARD\nPHOTO;ENCODING=b:" + strings.Repeat("QUFB", 1000) + "\nEND:VCARD\n"
	doc = extract(t, big, &gofastcore.Options{Limits: gofastcore.Limits{MaxDecodedBytes: 100}})
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded,
		gofastcore.DecodeLimitMessage("the rest of the encoded values are not decoded"))
}

// Every block of a message has its Message-ID, without the angle
// brackets, as Loc.Anchor (in a mailbox, each message its own); one
// longer than the bound is not given, with limit.exceeded.
func TestMessageIDAnchor(t *testing.T) {
	msg := "From: a@example.com\nSubject: Hi\nMessage-ID:  <abc.123@example.com> \n\nBody.\n\n> quoted\n"
	doc := extract(t, msg, nil)
	p := &doc.Parts[0]
	if len(p.Blocks) != 4 {
		t.Fatalf("blocks %q", texts(p))
	}
	for i, b := range p.Blocks {
		if b.Loc.Anchor != "abc.123@example.com" {
			t.Errorf("block %d anchor %q", i, b.Loc.Anchor)
		}
	}
	box := "From x\nMessage-ID: <one@x>\nSubject: 1\n\na\n\nFrom y\nSubject: 2\n\nb\n"
	doc = extract(t, box, nil)
	if got := doc.Parts[0].Blocks[0].Loc.Anchor + "|" + doc.Parts[1].Blocks[0].Loc.Anchor; got != "one@x|" {
		t.Errorf("mailbox anchors %q", got)
	}
	long := "From: a@example.com\nMessage-ID: <" + strings.Repeat("x", 3000) + "@x>\n\nBody.\n"
	doc = extract(t, long, nil)
	if doc.Parts[0].Blocks[0].Loc.Anchor != "" {
		t.Error("a long Message-ID given as the anchor")
	}
	one(t, &doc.Parts[0], gofastcore.WarnLimitExceeded, "longer than 2048 bytes", "(Message-ID: 1 identifier)")
	data := msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
		{ID: 0x0037, Value: "Subject"}, {ID: 0x1000, Value: "Body."}, {ID: 0x1035, Value: "<m@example.com>"},
	}})
	doc = extract(t, string(data), nil)
	for i, b := range doc.Parts[0].Blocks {
		if b.Loc.Anchor != "m@example.com" {
			t.Errorf(".msg block %d anchor %q", i, b.Loc.Anchor)
		}
	}
}

// A picture of an HTML body (multipart/related, "cid:") has the ID
// "cid:" and its Content-ID, the address the HTML gives it, and is not
// named as an attachment; a part of the related body that the HTML does
// not refer to still is.
func TestRelatedPictures(t *testing.T) {
	msg := "From: a@example.com\nSubject: s\nContent-Type: multipart/related; boundary=r\n\n" +
		"--r\nContent-Type: text/html\n\n<p>Hi</p><img src=\"CID:logo1@x\" alt=\"Logo\">\n" +
		"--r\nContent-Type: image/gif; name=logo.gif\nContent-ID: <logo1@x>\n\nGIF89a-one\n" +
		"--r\nContent-Type: image/gif; name=other.gif\nContent-ID: <other@x>\n\nGIF89a-two\n" +
		"--r--\n"
	var got []seen
	doc := extract(t, msg, &gofastcore.Options{Child: dispatcher(&got)})
	p := &doc.Parts[0]
	var ids []string
	for _, b := range p.Blocks {
		if b.Image != nil {
			ids = append(ids, b.Image.ID)
		}
	}
	if len(ids) != 2 || ids[0] != "cid:logo1@x" || !strings.HasPrefix(ids[1], "cid:other@x") {
		t.Errorf("image IDs %q", ids)
	}
	if h := p.Blocks[1].Text; !strings.HasSuffix(h, "\nAttachments: other.gif") {
		t.Errorf("headers %q", h)
	}
	if len(doc.Children) != 3 {
		t.Errorf("%d children", len(doc.Children))
	}
	// The root named by start, after the pictures.
	msg = "From: a@example.com\nContent-Type: multipart/related; boundary=r; start=\"<root@x>\"\n\n" +
		"--r\nContent-Type: image/gif; name=logo.gif\nContent-ID: <logo1@x>\n\nGIF89a-one\n" +
		"--r\nContent-Type: text/html\nContent-ID: <root@x>\n\n<img src=\"cid:logo1@x\">\n" +
		"--r--\n"
	doc = extract(t, msg, &gofastcore.Options{Child: dispatcher(new([]seen))})
	if h := doc.Parts[0].Blocks[0].Text; !strings.HasSuffix(h, "\nAttachments: logo.gif") {
		t.Errorf("a picture before its root is named: %q", h)
	}
	// start written after 64 other parameters is still read (go-fast-core
	// v0.4.7, rfc822.Used). The first part's HTML shows the picture; the
	// root start names does not, so the picture is named as an attachment
	// only when start is read.
	var many strings.Builder
	for i := range 64 {
		fmt.Fprintf(&many, "; x%d=y", i)
	}
	msg = "From: a@example.com\nContent-Type: multipart/related; boundary=r" + many.String() + "; start=\"<root@x>\"\n\n" +
		"--r\nContent-Type: text/html\n\n<img src=\"cid:logo1@x\">\n" +
		"--r\nContent-Type: image/gif; name=logo.gif\nContent-ID: <logo1@x>\n\nGIF89a-one\n" +
		"--r\nContent-Type: text/html\nContent-ID: <root@x>\n\n<p>The root.</p>\n" +
		"--r--\n"
	doc = extract(t, msg, &gofastcore.Options{Child: dispatcher(new([]seen))})
	if h := doc.Parts[0].Blocks[0].Text; !strings.HasSuffix(h, "\nAttachments: logo.gif") {
		t.Errorf("start past 64 parameters: the root is not the part it names: %q", h)
	}
	// In a mailbox, one Content-ID given to other bytes in a later
	// message: equal IDs mean equal bytes, so the later is named by its
	// bytes.
	relMsg := "Subject: s\nContent-Type: multipart/related; boundary=r\n\n--r\nContent-Type: text/html\n\n<img src=\"cid:a\">\n--r\nContent-Type: image/gif\nContent-ID: <a>\n\n"
	box := "From x\n" + relMsg + "GIF89a-one\n--r--\n\nFrom y\n" + relMsg + "GIF89a-two\n--r--\n"
	doc = extract(t, box, &gofastcore.Options{Child: dispatcher(new([]seen))})
	imageOf := func(p *gofastcore.Part) *gofastcore.Image {
		for _, b := range p.Blocks {
			if b.Image != nil {
				return b.Image
			}
		}
		return nil
	}
	a, b := imageOf(&doc.Parts[0]), imageOf(&doc.Parts[1])
	if a == nil || b == nil || a.ID != "cid:a" || !strings.HasPrefix(b.ID, "sha256-") {
		t.Errorf("mailbox IDs %+v %+v", a, b)
	}
	// An Outlook message's hidden picture, by PR_ATTACH_CONTENT_ID.
	data := msgtest.Build(msgtest.Msg{
		Props: []msgtest.Prop{{ID: 0x0037, Value: "Subject"}, {ID: 0x1000, Value: "Body."}},
		Attachments: []msgtest.Attachment{{Props: []msgtest.Prop{
			{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "logo.gif"}, {ID: 0x370E, Value: "image/gif"},
			{ID: 0x3712, Value: "logo@x"}, {ID: 0x7FFE, Value: true}, {ID: 0x3701, Value: []byte("GIF89a")},
		}}},
	})
	doc = extract(t, string(data), &gofastcore.Options{Child: dispatcher(new([]seen))})
	var msgIDs []string
	for _, b := range doc.Parts[0].Blocks {
		if b.Image != nil {
			msgIDs = append(msgIDs, b.Image.ID)
		}
	}
	if len(msgIDs) != 1 || msgIDs[0] != "cid:logo@x" {
		t.Errorf(".msg image IDs %q", msgIDs)
	}
}

// A text/plain alternative that does not give the blocks is read by this
// library as the message's body is (quotes, signature, format=flowed),
// into an embedded document of format txt, with or without a Child.
func TestTextAlternative(t *testing.T) {
	msg := "From: a@example.com\nContent-Type: multipart/alternative; boundary=a\n\n" +
		"--a\nContent-Type: text/plain\n\nFirst.\n" +
		"--a\nContent-Type: text/plain; charset=utf-8; format=flowed; delsp=yes\n\n> quoted\n\nsoft \nline\n-- \nSig\n" +
		"--a--\n"
	for _, opts := range []*gofastcore.Options{nil, {Child: dispatcher(new([]seen))}} {
		doc := extract(t, msg, opts)
		if len(doc.Children) != 1 {
			t.Fatalf("%d children", len(doc.Children))
		}
		c := doc.Children[0]
		if c.Source.Format != "txt" || c.Source.MIME != "text/plain" || len(c.Parts) != 1 {
			t.Fatalf("child %+v", c.Source)
		}
		equal(t, "blocks", texts(&c.Parts[0]), []string{"quote: quoted", "paragraph: softline", "paragraph: Sig"})
		if c.Parts[0].Blocks[2].Attrs[gofastemail.AttrRole] != gofastemail.RoleSignature {
			t.Errorf("signature %+v", c.Parts[0].Blocks[2])
		}
	}
}
