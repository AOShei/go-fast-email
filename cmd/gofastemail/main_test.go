package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	gofasthtml "github.com/go-fast-docs/go-fast-html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	inner := "From: c@example.com\nSubject: inner\n\nInner body.\n"
	eml := "From: a@example.com\nSubject: hello\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nOuter body.\n" +
		"--b\nContent-Type: message/rfc822\n\n" + inner + "--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=x.pdf\n\n%PDF\n--b--\n"
	if err := os.WriteFile(filepath.Join(dir, "a.eml"), []byte(eml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.mbox"), []byte("From x\nSubject: one\n\nfirst\n\nFrom y\nSubject: two\n\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{filepath.Join(dir, "a.eml")}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	var doc gofastcore.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Metadata.Title != "hello" || len(doc.Children) != 2 || doc.Children[0].Metadata.Title != "inner" {
		t.Fatalf("document %+v", doc.Metadata)
	}
	out.Reset()
	if code := run(context.Background(), []string{"-format", "text", "-parts", "2", filepath.Join(dir, "b.mbox")}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if !strings.Contains(out.String(), "second") || strings.Contains(out.String(), "first") {
		t.Fatalf("text:\n%s", out.String())
	}
	if code := run(context.Background(), []string{"-format", "nope", dir}, &out, &errs); code != 2 {
		t.Fatalf("bad flag: exit %d", code)
	}
}

// TestInvitation: an invitation's text/calendar alternative becomes a
// calendar child with its blocks, and a directory's .ics and .vcf files
// are read.
func TestInvitation(t *testing.T) {
	dir := t.TempDir()
	ics := "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:u1\r\nSUMMARY:Review\r\nDTSTART:20261201T090000Z\r\nDESCRIPTION:Bring notes.\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	eml := "From: a@example.com\nSubject: Invitation\nContent-Type: multipart/alternative; boundary=b\n\n" +
		"--b\nContent-Type: text/plain\n\nYou are invited.\n" +
		"--b\nContent-Type: text/calendar; charset=utf-8; method=REQUEST\n\n" + ics + "--b--\n"
	for name, data := range map[string]string{"a.eml": eml, "b.ics": ics, "c.vcf": "BEGIN:VCARD\nFN:Ann\nEND:VCARD\n", "d.txt": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{filepath.Join(dir, "a.eml")}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	var doc gofastcore.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Children) != 1 {
		t.Fatalf("%d children", len(doc.Children))
	}
	c := doc.Children[0]
	if c.Source.Format != "ics" || len(c.Parts) != 1 {
		t.Fatalf("child %+v", c.Source)
	}
	var got []string
	for _, b := range c.Parts[0].Blocks {
		got = append(got, b.Kind.String()+": "+b.Text+" #"+b.Loc.Anchor)
	}
	want := []string{"heading: Review #u1", "paragraph: Start: 2026-12-01T09:00:00Z #u1", "paragraph: Bring notes. #u1"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("child blocks %q", got)
	}
	out.Reset()
	if code := run(context.Background(), []string{"-format", "text", dir}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	for _, s := range []string{"==> " + filepath.Join(dir, "b.ics"), "==> " + filepath.Join(dir, "c.vcf"), "Ann"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("no %q in\n%s", s, out.String())
		}
	}
	if strings.Contains(out.String(), "d.txt") {
		t.Error("d.txt read from the directory")
	}
}

func TestDisplayFlag(t *testing.T) {
	cases := []struct {
		value string
		want  gofastcore.Display
		err   bool
	}{
		{"true", gofastcore.DisplayAny, false}, // the flag given alone
		{"all", gofastcore.DisplayAny, false},
		{"false", 0, false},
		{"", 0, false},
		{"hidden", gofastcore.DisplayHidden, false},
		{"no_ink", gofastcore.DisplayNoInk, false},
		{"hidden,no_ink", gofastcore.DisplayHidden | gofastcore.DisplayNoInk, false},
		{"hidden+no_ink", gofastcore.DisplayHidden | gofastcore.DisplayNoInk, false},
		{"unknown", 0, true},
		{"nope", 0, true},
	}
	for _, c := range cases {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(&bytes.Buffer{})
		rf := gofastcore.AddRenderFlags(fs)
		err := fs.Parse([]string{"-exclude-display=" + c.value})
		var ro gofastcore.RenderOptions
		rf.Apply(&ro)
		if (err != nil) != c.err || (err == nil && ro.ExcludeDisplay != c.want) {
			t.Errorf("-exclude-display=%s: %v, %v; want %v, error %v", c.value, ro.ExcludeDisplay, err, c.want, c.err)
		}
	}
}

func TestRenderFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.eml")
	if err := os.WriteFile(path, []byte("From: a@example.com\nSubject: hello\n\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-exclude-display"},
		{"-exclude-display=hidden"},
		{"-exclude-display=all"},
		{"-furniture", "-stored", "-part-markers", "-exclude-display=hidden,no_ink"},
	} {
		var out, errs bytes.Buffer
		args = append(args, "-format", "text", path)
		if code := run(context.Background(), args, &out, &errs); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errs.String())
		}
		if !strings.Contains(out.String(), "Body.") {
			t.Errorf("%v: text:\n%s", args, out.String())
		}
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"-exclude-display=unknown", path}, &out, &errs); code != 2 {
		t.Fatalf("-exclude-display=unknown: exit %d", code)
	}
	if !strings.Contains(errs.String(), "the reasons are hidden, no_ink\n") {
		t.Errorf("error does not list exactly the reasons: %s", errs.String())
	}
}

// rtfLiteral is compressed RTF of literal bytes only ([MS-OXRTFCP]),
// ended by a reference to the dictionary's write position.
func rtfLiteral(text string) []byte {
	var body []byte
	write := 207
	for i := 0; i < len(text); i += 8 {
		end := min(i+8, len(text))
		body = append(body, 0)
		body = append(body, text[i:end]...)
		write += end - i
	}
	if len(text)%8 == 0 {
		body = append(body, 0x01)
	} else {
		body[len(body)-(len(text)%8)-1] |= 1 << (len(text) % 8)
	}
	ref := (write & 4095) << 4
	body = append(body, byte(ref>>8), byte(ref))
	head := make([]byte, 16)
	binary.LittleEndian.PutUint32(head[0:], uint32(len(body)+12))
	binary.LittleEndian.PutUint32(head[4:], uint32(len(text)))
	binary.LittleEndian.PutUint32(head[8:], 0x75465A4C)
	return append(head, body...)
}

// runText runs the command with -format text over one file and returns
// what it printed.
func runText(t *testing.T, path string, flags ...string) string {
	t.Helper()
	var out, errs bytes.Buffer
	args := append(append([]string{"-format", "text"}, flags...), path)
	if code := run(context.Background(), args, &out, &errs); code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, errs.String())
	}
	return out.String()
}

// The command reads HTML and RTF bodies with go-fast-html and go-fast-rtf:
// their text is in the text output.
func TestBodiesReadAsChildren(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"html.eml": []byte("From: a@example.com\nSubject: html\nContent-Type: text/html; charset=utf-8\n\n<html><body><p>Hello <b>from HTML</b></p></body></html>\n"),
		"alt.eml": []byte("From: a@example.com\nSubject: alt\nContent-Type: multipart/alternative; boundary=b\n\n" +
			"--b\nContent-Type: text/plain\n\nPlain version.\n--b\nContent-Type: text/html\n\n<p>Rich version.</p>\n--b--\n"),
		"rtf.eml": []byte("From: a@example.com\nSubject: rtf\nContent-Type: multipart/mixed; boundary=b\n\n" +
			"--b\n\nSee attached.\n--b\nContent-Type: application/rtf\nContent-Disposition: attachment; filename=n.rtf\n\n{\\rtf1 Attached rich text.}\n--b--\n"),
		"html.msg": msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
			{ID: 0x0037, Value: "html"},
			{ID: 0x1013, Value: []byte("<p>Outlook HTML body.</p>")},
		}}),
		"rtf.msg": msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
			{ID: 0x0037, Value: "rtf"},
			{ID: 0x1009, Value: rtfLiteral("{\\rtf1 Outlook RTF body.}")},
		}}),
		// The charset only in the MIME header (or PR_INTERNET_CPID), none
		// in the HTML: "\xcf\xf0\xe8\xe2\xe5\xf2" is windows-1251.
		"cp1251.eml": []byte("From: a@example.com\nSubject: cp1251\nContent-Type: text/html; charset=windows-1251\n\n<p>\xcf\xf0\xe8\xe2\xe5\xf2</p>\n"),
		// PR_INTERNET_CPID 950 must reach go-fast-html as a label it
		// knows ("big5", not "cp950"): "\xa4\xa4\xa4\xe5" is Big5.
		"big5.msg": msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
			{ID: 0x0037, Value: "big5"},
			{ID: 0x3FDE, Value: int32(950)},
			{ID: 0x1013, Value: []byte("<p>\xa4\xa4\xa4\xe5</p>")},
		}}),
		"cp1251.msg": msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{
			{ID: 0x0037, Value: "cp1251"},
			{ID: 0x3FDE, Value: int32(1251)},
			{ID: 0x1013, Value: []byte("<p>\xcf\xf0\xe8\xe2\xe5\xf2</p>")},
		}}),
	}
	want := map[string][]string{
		"html.eml":   {"Hello from HTML", "[child 1"},
		"alt.eml":    {"Plain version.", "Rich version."},
		"rtf.eml":    {"See attached.", "Attached rich text.", "[child 1: n.rtf]"},
		"html.msg":   {"Outlook HTML body.", "[child 1"},
		"rtf.msg":    {"Outlook RTF body.", "[child 1"},
		"cp1251.eml": {"\u041f\u0440\u0438\u0432\u0435\u0442"},
		"cp1251.msg": {"\u041f\u0440\u0438\u0432\u0435\u0442"},
		"big5.msg":   {"\u4e2d\u6587"},
	}
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		text := runText(t, path)
		for _, w := range want[name] {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q not in text:\n%s", name, w, text)
			}
		}
	}
}

// -children is on by default; -children=false leaves out each child's
// text and the line naming it.
func TestChildrenFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.eml")
	eml := "From: a@example.com\nSubject: hello\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nOuter body.\n" +
		"--b\nContent-Type: text/html\nContent-Disposition: attachment; filename=page.html\n\n<p>Child body.</p>\n--b--\n"
	if err := os.WriteFile(path, []byte(eml), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{nil, {"-children"}, {"-children=true"}} {
		text := runText(t, path, flags...)
		if !strings.Contains(text, "Outer body.") || !strings.Contains(text, "Child body.") || !strings.Contains(text, "[child 1: page.html]") {
			t.Errorf("%v: text:\n%s", flags, text)
		}
	}
	text := runText(t, path, "-children=false")
	if !strings.Contains(text, "Outer body.") || strings.Contains(text, "Child body.") || strings.Contains(text, "[child 1") {
		t.Errorf("-children=false: text:\n%s", text)
	}

	// An HTML-only message: its body is a child.
	html := filepath.Join(dir, "b.eml")
	if err := os.WriteFile(html, []byte("From: a@example.com\nSubject: h\nContent-Type: text/html\n\n<p>Only HTML.</p>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text := runText(t, html); !strings.Contains(text, "Only HTML.") || !strings.Contains(text, "[child 1") {
		t.Errorf("default: text:\n%s", text)
	}
	if text := runText(t, html, "-children=false"); strings.Contains(text, "Only HTML.") || strings.Contains(text, "[child 1") {
		t.Errorf("-children=false: text:\n%s", text)
	}
	if text := runText(t, html, "-format", "markdown"); !strings.Contains(text, "Only HTML.") || !strings.Contains(text, "<!-- child 1") {
		t.Errorf("markdown:\n%s", text)
	}
}

// An attachment declared application/octet-stream (or with no type), as
// Outlook stores many (POI's attachment_test_msg.msg: pj1.txt;
// lots-of-recipients.msg: an attached .eml), is read by the extractor its
// file name's extension stands for; other types are not second-guessed.
func TestDispatcherByExtension(t *testing.T) {
	child := dispatcher(&gofastemail.Extractor{})
	for _, c := range []struct{ name, mime, body, format string }{
		{"pj1.txt", "application/octet-stream", "Plain text.", "txt"},
		{"Fwd_ Note.EML", "application/octet-stream", "Subject: inner\n\nInner body.\n", "eml"},
		{"page.htm", "", "<p>Page</p>", "html"},
		{"notes.rtf", "application/octet-stream", "{\\rtf1 Notes}", "rtf"},
		{"data.CSV", "application/octet-stream", "a,b\n1,2\n", "csv"},
		{"data.tab", "", "a\tb\n", "tsv"},
		{"nb.ipynb", "application/octet-stream", `{"nbformat":4,"cells":[{"cell_type":"markdown","source":"x"}]}`, "ipynb"},
	} {
		doc, err := child(context.Background(), c.name, c.mime, strings.NewReader(c.body), int64(len(c.body)), &gofastcore.Options{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if doc.Source.Format != c.format {
			t.Errorf("%s: format %q, want %q", c.name, doc.Source.Format, c.format)
		}
	}
	for _, c := range []struct{ name, mime string }{{"x.bin", "application/octet-stream"}, {"x.txt", "application/pdf"}} {
		if _, err := child(context.Background(), c.name, c.mime, strings.NewReader("x"), 1, &gofastcore.Options{}); !errors.Is(err, gofastcore.ErrUnsupported) {
			t.Errorf("%s %s: %v", c.name, c.mime, err)
		}
	}
}

func TestMediaType(t *testing.T) {
	for v, want := range map[string]string{
		"text/html; charset=utf-8": "text/html",
		"Application/RTF":          "application/rtf",
		"text/plain; bad":          "text/plain",
	} {
		if got := mediaType(v); got != want {
			t.Errorf("mediaType(%q) = %q, want %q", v, got, want)
		}
	}
}

// CSV, TSV, notebook and EPUB attachments go to go-fast-html by their
// declared type; header=present gives the first row as a header row, and
// the charset parameter is the encoding.
func TestDispatcherNewTypes(t *testing.T) {
	child := dispatcher(&gofastemail.Extractor{})
	read := func(name, mime, body string) *gofastcore.Document {
		t.Helper()
		doc, err := child(context.Background(), name, mime, strings.NewReader(body), int64(len(body)), &gofastcore.Options{})
		if err != nil {
			t.Fatalf("%s: %v", mime, err)
		}
		if err := doc.Validate(); err != nil {
			t.Fatalf("%s: Validate: %v", mime, err)
		}
		return doc
	}
	table := func(doc *gofastcore.Document) *gofastcore.Table {
		t.Helper()
		if len(doc.Parts) == 0 || len(doc.Parts[0].Blocks) == 0 || doc.Parts[0].Blocks[0].Table == nil {
			t.Fatalf("no table: %+v", doc.Parts)
		}
		return doc.Parts[0].Blocks[0].Table
	}
	doc := read("x.bin", "text/csv; header=present; charset=windows-1252", "name,caf\xe9\n1,2\n")
	if tb := table(doc); doc.Source.Format != "csv" || tb.HeaderRows != 1 || tb.Rows[0][1] != "caf\u00e9" {
		t.Errorf("csv: %s %+v", doc.Source.Format, tb)
	}
	if tb := table(read("x", "text/csv", "a,b\n")); tb.HeaderRows != 0 {
		t.Errorf("csv without header=present: %+v", tb)
	}
	if doc := read("x", "Text/Tab-Separated-Values; header=Present", "a\tb\n"); doc.Source.Format != "tsv" || table(doc).HeaderRows != 1 {
		t.Errorf("tsv: %s", doc.Source.Format)
	}
	nb := `{"nbformat":4,"nbformat_minor":5,"cells":[{"cell_type":"code","source":"print(1)","outputs":[{"output_type":"stream","name":"stdout","text":"1"}]}]}`
	if doc := read("x", "application/x-ipynb+json", nb); doc.Source.Format != "ipynb" || len(doc.Parts[0].Blocks) != 2 {
		t.Errorf("ipynb: %s %+v", doc.Source.Format, doc.Parts)
	}
	if _, err := child(context.Background(), "x.epub", "application/epub+zip", strings.NewReader("not a zip"), 9, &gofastcore.Options{}); !errors.Is(err, gofastcore.ErrMalformed) {
		t.Errorf("epub: %v (want go-fast-html's ErrMalformed for a broken archive)", err)
	}
	if got := headerPresent("text/csv; header=absent"); got {
		t.Error("header=absent")
	}
}

// TestDispatcherCharset: an HTML or text attachment that declares no set
// and whose set go-fast-html cannot determine is refused with
// ErrEncodingUnknown; with -charset (Extractor.Charset) it is read in it.
// A set the attachment declares is not overridden.
func TestDispatcherCharset(t *testing.T) {
	czech, err := os.ReadFile("../../testdata/encoding/cs.cp1250")
	if err != nil {
		t.Fatal(err)
	}
	page := "<p>" + string(czech[:600]) + "</p>"
	_, err = dispatcher(&gofastemail.Extractor{})(context.Background(), "a.html", "text/html", strings.NewReader(page), int64(len(page)), &gofastcore.Options{})
	if !errors.Is(err, gofasthtml.ErrEncodingUnknown) {
		t.Fatalf("without -charset: %v", err)
	}
	doc, err := dispatcher(&gofastemail.Extractor{Charset: "windows-1250"})(context.Background(), "a.html", "text/html", strings.NewReader(page), int64(len(page)), &gofastcore.Options{})
	if err != nil {
		t.Fatalf("with -charset: %v", err)
	}
	if !strings.Contains(doc.Text(), "pokrývá přibližně") {
		t.Fatalf("with -charset: %.100q", doc.Text())
	}
	// Declared: the attachment's own set wins.
	doc, err = dispatcher(&gofastemail.Extractor{Charset: "windows-1250"})(context.Background(), "a.html", "text/html; charset=windows-1252",
		strings.NewReader("<p>caf\xe9"), 7, &gofastcore.Options{})
	if err != nil {
		t.Fatalf("declared: %v", err)
	}
	if !strings.Contains(doc.Text(), "café") {
		t.Fatalf("declared: %q", doc.Text())
	}
}

// TestDispatcherCalendarCharset: the charset parameter of a text/calendar
// or vCard part is the set of its values that declare none; a value's own
// CHARSET wins.
func TestDispatcherCalendarCharset(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:caf\xe9\r\nDESCRIPTION;CHARSET=windows-1250:\xe8aj\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	for _, mt := range []string{"text/calendar; charset=windows-1252; method=REQUEST", "text/vcard; charset=windows-1252"} {
		src := ics
		if strings.HasPrefix(mt, "text/vcard") {
			src = "BEGIN:VCARD\r\nFN:caf\xe9\r\nNOTE;CHARSET=windows-1250:\xe8aj\r\nEND:VCARD\r\n"
		}
		doc, err := dispatcher(&gofastemail.Extractor{Charset: "koi8-r"})(context.Background(), "invite.ics", mt, strings.NewReader(src), int64(len(src)), &gofastcore.Options{})
		if err != nil {
			t.Fatalf("%s: %v", mt, err)
		}
		if text := doc.Text(); !strings.Contains(text, "café") || !strings.Contains(text, "čaj") {
			t.Errorf("%s: %q", mt, text)
		}
	}
}

// TestDispatcherHTMLFormats: JSON, YAML, saved web page (MHTML) and
// subtitle attachments go to go-fast-html by their declared type, or by
// their extension when the type says nothing; XHTML is read as XHTML, so
// a self-closing script closes.
func TestDispatcherHTMLFormats(t *testing.T) {
	child := dispatcher(&gofastemail.Extractor{})
	const mht = "From: <Saved by Blink>\r\nSubject: page\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; type=\"text/html\"; boundary=\"B\"\r\n\r\n--B\r\nContent-Type: text/html\r\nContent-Location: https://example.org/\r\n\r\n<p>Saved page.</p>\r\n--B--\r\n"
	for _, c := range []struct{ name, mime, body, format, text string }{
		{"x", "application/json", `{"title":"Report"}`, "json", "Report"},
		{"data.json", "application/octet-stream", `{"title":"Report"}`, "json", "Report"},
		{"rows.ndjson", "", `{"a":"one"}` + "\n" + `{"a":"two"}` + "\n", "json", "one"},
		{"x", "application/yaml", "title: Report\n", "yaml", "Report"},
		{"conf.YML", "application/octet-stream", "title: Report\n", "yaml", "Report"},
		{"x", "application/x-subrip", "1\n00:00:01,000 --> 00:00:02,000\nHello there.\n", "srt", "Hello there."},
		{"talk.vtt", "application/octet-stream", "WEBVTT\n\n00:01.000 --> 00:02.000\nHello there.\n", "vtt", "Hello there."},
		{"x", "multipart/related", mht, "mht", "Saved page."},
		{"page.mhtml", "application/octet-stream", mht, "mht", "Saved page."},
		{"x", "application/xhtml+xml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Before<script src="a.js"/></p><p>After.</p></body></html>`, "xhtml", "After."},
	} {
		doc, err := child(context.Background(), c.name, c.mime, strings.NewReader(c.body), int64(len(c.body)), &gofastcore.Options{})
		if err != nil {
			t.Errorf("%s %s: %v", c.name, c.mime, err)
			continue
		}
		if err := doc.Validate(); err != nil {
			t.Errorf("%s %s: Validate: %v", c.name, c.mime, err)
		}
		if doc.Source.Format != c.format {
			t.Errorf("%s %s: format %q, want %q", c.name, c.mime, doc.Source.Format, c.format)
		}
		if got := doc.Text(); !strings.Contains(got, c.text) {
			t.Errorf("%s %s: text %q, want %q in it", c.name, c.mime, got, c.text)
		}
	}
}

// -children=separate writes each embedded document as a document of its
// own after its message, each traced to where it stands in it.
func TestChildrenSeparate(t *testing.T) {
	dir := t.TempDir()
	eml := "From: a@example.com\r\nSubject: S\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain\r\n\r\nHello.\r\n" +
		"--b\r\nContent-Type: text/plain; name=n.txt\r\nContent-Disposition: attachment; filename=n.txt\r\n\r\nA note.\r\n" +
		"--b--\r\n"
	path := filepath.Join(dir, "m.eml")
	if err := os.WriteFile(path, []byte(eml), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"-children=separate", path}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d documents: %s", len(lines), out.String())
	}
	var parent, child gofastcore.Document
	if json.Unmarshal([]byte(lines[0]), &parent) != nil || json.Unmarshal([]byte(lines[1]), &child) != nil {
		t.Fatal("not JSON documents")
	}
	o := child.Source.Origin
	if len(parent.Children) != 0 || o == nil || o.Path != "1" || o.Parent != "m.eml" || o.Part != 1 ||
		!strings.HasPrefix(eml[o.Loc.Offset:], "A note.") {
		t.Errorf("parent children %d, child origin %+v", len(parent.Children), o)
	}
	if text := runText(t, path, "-children=separate"); !strings.Contains(text, "Hello.") || !strings.Contains(text, "A note.") {
		t.Errorf("text %q", text)
	}
}

// TestRemarksCountEmbeddedDocuments: an attachment that could not be read
// carries its warning (child.failed, severity error) on the embedded
// document, and the line the command writes on standard error for the
// file counts it (go-fast-core v0.8.0, Document.Remarks; before, only the
// message's own warnings were counted and nothing was written). The file
// was read: the exit status is 0. -quiet writes nothing.
func TestRemarksCountEmbeddedDocuments(t *testing.T) {
	dir := t.TempDir()
	eml := "From: a@example.com\nSubject: book\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nSee the book.\n" +
		"--b\nContent-Type: application/epub+zip\nContent-Disposition: attachment; filename=x.epub\n\nnot a zip\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=x.pdf\n\n%PDF\n--b--\n"
	path := filepath.Join(dir, "book.eml")
	if err := os.WriteFile(path, []byte(eml), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{path}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	var doc gofastcore.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Children) != 2 || len(doc.Children[0].Warnings) != 1 || doc.Children[0].Warnings[0].Code != gofastcore.WarnChildFailed ||
		len(doc.Children[1].Warnings) != 1 || doc.Children[1].Warnings[0].Code != gofastcore.WarnChildUnsupported {
		t.Fatalf("children %+v", doc.Children)
	}
	// The attachment of a format the command does not read is a warning,
	// not an error: it is not in the line.
	if got, want := errs.String(), path+": warnings: child.failed\n"; got != want {
		t.Errorf("standard error %q, want %q", got, want)
	}
	out.Reset()
	errs.Reset()
	if code := run(context.Background(), []string{"-quiet", path}, &out, &errs); code != 0 || errs.Len() != 0 {
		t.Errorf("-quiet: exit %d, standard error %q", code, errs.String())
	}
}

// An HTML body's event handler code and an RTF attachment's PRINT field
// reach the document through the readers the command uses: go-fast-html
// v0.16.0 reads the code of an on... attribute as text into the stored
// part (a code block, stored macro, named by the attribute), and
// go-fast-rtf v0.12.0 counts a PRINT field in input.active_content.
// With go-fast-html v0.15.0 and go-fast-rtf v0.11.0 neither was given.
func TestChildrenActiveContent(t *testing.T) {
	dir := t.TempDir()
	eml := "From: a@example.com\nSubject: active\nContent-Type: multipart/mixed; boundary=b\n\n" +
		"--b\nContent-Type: text/html; charset=utf-8\n\n<p onclick=\"go()\">Click.</p>\n" +
		"--b\nContent-Type: application/rtf\nContent-Disposition: attachment; filename=p.rtf\n\n" +
		"{\\rtf1 Before {\\field{\\*\\fldinst PRINT \"\\\\p x\"}{\\fldrslt }} after.}\n--b--\n"
	path := filepath.Join(dir, "active.eml")
	if err := os.WriteFile(path, []byte(eml), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"-quiet", path}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	var doc gofastcore.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Children) != 2 {
		t.Fatalf("%d children", len(doc.Children))
	}
	html, rtf := doc.Children[0], doc.Children[1]
	handler := false
	for _, p := range html.Parts {
		for _, b := range p.Blocks {
			if b.Kind == gofastcore.KindCode && b.Text == "go()" && b.Attrs[gofastcore.AttrStored] == "macro" && b.Attrs["name"] == "onclick" {
				handler = true
			}
		}
	}
	if !handler {
		t.Errorf("the HTML body: no stored code block for its onclick handler: %+v", html.Parts)
	}
	printer := false
	for _, w := range rtf.Warnings {
		if w.Code == gofastcore.WarnInputActiveContent && strings.Contains(w.Message, "field that sends code to the printer") {
			printer = true
		}
	}
	if !printer {
		t.Errorf("the RTF attachment: no PRINT field in input.active_content: %+v", rtf.Warnings)
	}
}
