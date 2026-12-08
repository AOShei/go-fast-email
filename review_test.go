package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

// utf16Name is a directory entry's name as a compound file stores it.
func utf16Name(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// pointAt makes every directory entry named from share the sectors of the
// entry named to: a stream stored once and read many times.
func pointAt(t *testing.T, data []byte, from, to string) int {
	t.Helper()
	at := bytes.Index(data, utf16Name(to))
	if at < 0 || at%128 != 0 {
		t.Fatalf("no entry %s", to)
	}
	start, size := data[at+116:at+120], data[at+120:at+128]
	n := 0
	name := utf16Name(from)
	for i := 0; ; {
		j := bytes.Index(data[i:], name)
		if j < 0 {
			break
		}
		i += j
		if i%128 == 0 {
			copy(data[i+116:], start)
			copy(data[i+120:], size)
			n++
		}
		i += len(name)
	}
	return n
}

// A compound file can give many properties the same sectors. What is
// stored once is read as often as it is named, and must count against the
// limits each time: 300 recipients whose names are one stream of 512 KiB
// are 150 MiB of names.
func TestMsgSharedStreams(t *testing.T) {
	big := strings.Repeat("A", 256<<10)
	m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Subject"}, {ID: 0x6789, Value: big}}}
	for range 300 {
		m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
	}
	data := msgtest.Build(m)
	if n := pointAt(t, data, "__substg1.0_3001001F", "__substg1.0_6789001F"); n != 300 {
		t.Fatalf("%d entries patched", n)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)),
		&gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 1 << 20, MaxDecodedBytes: 4 << 20}})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
		t.Errorf("%d MiB allocated for a file of %d KiB", got>>20, len(data)>>10)
	}
	if !hasWarning(doc, gofastcore.WarnLimitExceeded) {
		t.Errorf("no limit.exceeded: %+v", doc.Parts[0].Warnings)
	}
}

// A header given many times has its values joined in Metadata.Extra;
// joining them one at a time copies what is joined so far each time.
func TestRepeatedHeaderIsLinear(t *testing.T) {
	data := "From: a\n" + strings.Repeat("X-A: "+strings.Repeat("v", 90)+"\n", 9_000) + "\nbody\n"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc := extract(t, data, nil)
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
		t.Errorf("%d MiB allocated for a header section of %d KiB", got>>20, len(data)>>10)
	}
	if n := strings.Count(doc.Metadata.Extra["x-a"], "\n"); n != 8_999 {
		t.Errorf("%d values joined", n+1)
	}
}

// Encoded words that never end: each start of one must not search the
// whole rest of the header for its end.
func TestUnendedEncodedWords(t *testing.T) {
	data := "From: a\nSubject: " + strings.Repeat("=?a?q?b ", 120_000) + "\n\nbody\n"
	start := time.Now()
	extract(t, data, nil)
	if d := time.Since(start); d > time.Second {
		t.Errorf("%v for a header of %d KiB", d, len(data)>>10)
	}
}

// Many recipients: finding each one's properties must not walk every
// entry of the directory each time.
func TestMsgManyRecipients(t *testing.T) {
	m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Subject"}}}
	for range 10_000 {
		m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
	}
	data := msgtest.Build(m)
	start := time.Now()
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("%v for %d recipients in %d KiB", d, len(m.Recipients), len(data)>>10)
	}
}

// The headers a mail program does not show are written with ligatures as
// their letters too, in a mailbox's note of headers.
func TestHeaderNotesExpandLigatures(t *testing.T) {
	ffi := string(rune(0xFB03)) // the ligature ffi
	for _, data := range []string{
		"From x\nFrom: a\nX-Note: o" + ffi + "ce\n\nbody\n",
	} {
		doc := extract(t, data, nil)
		found := false
		for _, b := range doc.Parts[0].Blocks {
			if strings.Contains(b.Text, "office") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: %q", data[:20], texts(&doc.Parts[0]))
		}
	}
}

// A mailbox of many tiny messages: looking at each message's header for a
// Content-Length must cost about the header, not a fixed 64 KiB.
func TestMboxTinyMessages(t *testing.T) {
	data := strings.Repeat("From x\nA: b\n\n", 400_000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc := extract(t, data, &gofastcore.Options{Parts: gofastcore.PartRange{First: 400_000}})
	runtime.ReadMemStats(&after)
	if len(doc.Parts) != 1 {
		t.Fatalf("%d parts", len(doc.Parts))
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 256<<20 {
		t.Errorf("%d MiB allocated for a mailbox of %d KiB", got>>20, len(data)>>10)
	}
	// A header longer than the first look still gives its Content-Length.
	body := "one\n\nFrom inside the body\n"
	msg := "From a\nX-Long: " + strings.Repeat("x", 3000) + "\nContent-Length: " + strconv.Itoa(len(body)) + "\n\n" + body
	doc = extract(t, msg+"\n"+msg, nil)
	if len(doc.Parts) != 2 {
		t.Errorf("%d parts", len(doc.Parts))
	}
}

// With a large decode budget, the recipients held before the text budget
// sees them are bounded by what the text budget has left.
func TestMsgSharedStreamsTextBudget(t *testing.T) {
	big := strings.Repeat("A", 256<<10)
	m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Subject"}, {ID: 0x6789, Value: big}}}
	for range 300 {
		m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
	}
	data := msgtest.Build(m)
	pointAt(t, data, "__substg1.0_3001001F", "__substg1.0_6789001F")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)),
		&gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 1 << 20, MaxDecodedBytes: 1 << 30}})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
		t.Errorf("%d MiB allocated for a file of %d KiB", got>>20, len(data)>>10)
	}
	if doc.Metadata.Title != "Subject" || !hasWarning(doc, gofastcore.WarnLimitExceeded) {
		t.Errorf("title %q, warnings %+v", doc.Metadata.Title, doc.Parts[0].Warnings)
	}
}

// An attachment met once the text limit is spent is listed, not read: its
// data is not read either, and so takes nothing from the decode budget
// and allocates nothing, though 200 attachments that are one stream of
// 1 MiB stand for 200 MiB. Each is listed with its size.
func TestMsgAttachmentsAfterTextCut(t *testing.T) {
	m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Cut"}, {ID: 0x1000, Value: strings.Repeat("Body text. ", 1000)}, {ID: 0x6789, Value: make([]byte, 1<<20)}}}
	for range 200 {
		m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
			{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "a.bin"}, {ID: 0x3701, Value: []byte{0}}}})
	}
	data := msgtest.Build(m)
	if n := pointAt(t, data, "__substg1.0_37010102", "__substg1.0_67890102"); n != 200 {
		t.Fatalf("%d entries patched", n)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)),
		&gofastcore.Options{Limits: gofastcore.Limits{MaxTextBytes: 4 << 10}})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	if got := after.TotalAlloc - before.TotalAlloc; got > 16<<20 {
		t.Errorf("%d MiB allocated for a file of %d KiB", got>>20, len(data)>>10)
	}
	if len(doc.Children) != 200 {
		t.Fatalf("%d children", len(doc.Children))
	}
	for _, c := range doc.Children {
		if c.Source.Size != 1<<20 || len(c.Parts) != 0 {
			t.Fatalf("child listed with size %d and %d parts", c.Source.Size, len(c.Parts))
		}
	}
	for _, w := range doc.Parts[0].Warnings {
		if strings.Contains(w.Message, "Limits.MaxDecodedBytes") {
			t.Errorf("the decode budget spent on what is not read: %s", w.Message)
		}
	}
}

// A message embedded in a message (message/rfc822, 8bit) and read by this
// library is read where it is, in the bytes of the message it is in, not
// copied once a level: three levels of a message of 9 MiB allocate about
// one copy of it, the outermost.
func TestEmbeddedMessageReadInPlace(t *testing.T) {
	const levels = 3
	payload := strings.Repeat("0123456789abcdef", 9<<16) // 9 MiB, past the pooled buffers
	msg := "From: a@example.com\r\nSubject: innermost\r\nMIME-Version: 1.0\r\nContent-Type: application/octet-stream\r\n\r\n" + payload
	for level := range levels - 1 {
		msg = fmt.Sprintf("From: a@example.com\r\nSubject: level %d\r\nMIME-Version: 1.0\r\nContent-Type: message/rfc822\r\n\r\n%s", level, msg)
	}
	read := 0
	opts := &gofastcore.Options{Child: func(ctx context.Context, _, mime string, r io.ReaderAt, size int64, o *gofastcore.Options) (*gofastcore.Document, error) {
		if strings.HasPrefix(mime, "message/") {
			read++
			return gofastemail.Extract(ctx, r, size, o)
		}
		return nil, gofastcore.ErrUnsupported
	}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	doc, err := gofastemail.Extract(context.Background(), strings.NewReader(msg), int64(len(msg)), opts)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	checkDoc(t, doc)
	if read != levels-1 {
		t.Fatalf("%d embedded messages read", read)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > uint64(len(msg))*3/2 {
		t.Errorf("%d MiB allocated for %d levels of a message of %d MiB", got>>20, levels, len(msg)>>20)
	}
	inner := doc
	for range levels - 1 {
		if len(inner.Children) != 1 {
			t.Fatalf("%d children", len(inner.Children))
		}
		inner = inner.Children[0]
	}
	if inner.Metadata.Title != "innermost" {
		t.Errorf("innermost message: title %q", inner.Metadata.Title)
	}
}

// An attachment that ExtractChild would only list, as there is no child
// extractor or the depth limit is reached, is not read either: 200
// attachments that are one stream of 1 MiB are listed with that size, and
// allocate little. A picture shown in the body is read all the same (its
// block is made of its bytes), and a TNEF stream at the depth limit is
// told by its first bytes, as when it is read.
func TestMsgAttachmentsOnlyListed(t *testing.T) {
	m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Listed"}, {ID: 0x1000, Value: "Body."}, {ID: 0x6789, Value: make([]byte, 1<<20)}}}
	for range 200 {
		m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
			{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "a.bin"}, {ID: 0x3701, Value: []byte{0}}}})
	}
	data := msgtest.Build(m)
	if n := pointAt(t, data, "__substg1.0_37010102", "__substg1.0_67890102"); n != 200 {
		t.Fatalf("%d entries patched", n)
	}
	small := msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Small"}, {ID: 0x1000, Value: "Body."}}, Attachments: []msgtest.Attachment{
		{Props: []msgtest.Prop{{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "logo.png"}, {ID: 0x370E, Value: "image/png"}, {ID: 0x7FFE, Value: true}, {ID: 0x3701, Value: []byte("\x89PNG")}}},
		{Props: []msgtest.Prop{{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "winmail.dat"}, {ID: 0x3701, Value: winmailDat()}}},
	}})
	called := 0
	child := func(context.Context, string, string, io.ReaderAt, int64, *gofastcore.Options) (*gofastcore.Document, error) {
		called++
		return nil, gofastcore.ErrUnsupported
	}
	for _, tc := range []struct {
		name string
		opts *gofastcore.Options
		tnef string // the media type the TNEF stream is listed with
	}{
		{"no child extractor", nil, ""},
		{"depth limit", &gofastcore.Options{Depth: gofastcore.DefaultMaxDepth, Child: child}, "application/ms-tnef"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), tc.opts)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		checkDoc(t, doc)
		if got := after.TotalAlloc - before.TotalAlloc; got > 16<<20 {
			t.Errorf("%s: %d MiB allocated for a file of %d KiB", tc.name, got>>20, len(data)>>10)
		}
		if called != 0 || len(doc.Children) != 200 {
			t.Fatalf("%s: child extractor called %d times, %d children", tc.name, called, len(doc.Children))
		}
		for _, c := range doc.Children {
			if c.Source.Size != 1<<20 || len(c.Parts) != 0 {
				t.Fatalf("%s: child listed with size %d and %d parts", tc.name, c.Source.Size, len(c.Parts))
			}
		}
		doc, err = gofastemail.Extract(context.Background(), bytes.NewReader(small), int64(len(small)), tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		checkDoc(t, doc)
		found := false
		for _, b := range doc.Parts[0].Blocks {
			if b.Kind == gofastcore.KindImage && b.Image != nil && strings.HasPrefix(b.Image.ID, "sha256-") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the picture's block has no ID made of its bytes", tc.name)
		}
		if called != 0 || len(doc.Children) != 2 {
			t.Fatalf("%s: child extractor called %d times, %d children", tc.name, called, len(doc.Children))
		}
		if w := doc.Children[1]; tc.tnef != "" && w.Source.MIME != tc.tnef {
			t.Errorf("%s: the TNEF stream listed as %q", tc.name, w.Source.MIME)
		}
	}
}
