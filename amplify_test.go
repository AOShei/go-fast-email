package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/limittest"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

// TestAmplification reads inputs that stand for far more than they are,
// under core's rule (limittest): what a reading holds must follow the
// limit it is read under, not what the input stands for. In an email the
// input stands for more where a compound file gives many streams the same
// sectors, or a stream more bytes than its sectors hold, and where
// compressed RTF (LZFu) copies runs of its dictionary. A case about the
// text limit sets the decode limit to the same value (go-fast-core's
// policy for these tests): the decode limit is the documented bound on
// the bytes decoded and held.
func TestAmplification(t *testing.T) {
	var cases []limittest.Case
	add := func(name string, stands int64, which string, data []byte, opts func(l gofastcore.Limits) *gofastcore.Options, check func(*gofastcore.Document) error) {
		if opts == nil {
			opts = func(l gofastcore.Limits) *gofastcore.Options { return &gofastcore.Options{Limits: l} }
		}
		if check == nil {
			check = func(doc *gofastcore.Document) error {
				if !limitWarned(doc) {
					return errors.New("no limit warning")
				}
				return nil
			}
		}
		t.Logf("%s: input %d KiB, stands for %d MiB", name, len(data)>>10, stands>>20)
		cases = append(cases, limittest.Case{Name: name + ", limit on " + which, Stands: stands, Run: func(limit int64) error {
			l := gofastcore.Limits{MaxDecodedBytes: limit}
			if which == "text" {
				// A case about the text limit sets the decode limit to
				// it too: the decode limit bounds the bytes decoded and
				// held, which the text limit does not.
				l = gofastcore.Limits{MaxTextBytes: limit, MaxDecodedBytes: limit}
			}
			doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts(l))
			if err != nil {
				return err
			}
			if err := check(doc); err != nil {
				return err
			}
			return doc.Validate()
		}})
	}
	const want = limittest.Ratio * limittest.High
	// The attachments of an Outlook message are read only for a child
	// extractor that reads them (with none, they are listed with their
	// sizes): where they carry what the input stands for, the case has
	// one, which takes what it is handed and reads none of it.
	reading := func(l gofastcore.Limits) *gofastcore.Options {
		return &gofastcore.Options{Limits: l, Child: func(context.Context, string, string, io.ReaderAt, int64, *gofastcore.Options) (*gofastcore.Document, error) {
			return nil, gofastcore.ErrUnsupported
		}}
	}

	// Compressed RTF of 1 MiB that decompresses to 8 MiB, the body of
	// 201 attached messages: each message's PR_RTF_COMPRESSED is the one
	// stream, which the compound file stores once.
	rtf, raw := lzfu(1 << 20)
	{
		n := int(want/raw) + 1
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "RTF"}, {ID: 0x6789, Value: rtf}}}
		for range n {
			inner := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "inner"}, {ID: 0x1009, Value: []byte{0}}}}
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{{ID: 0x3707, Value: "inner.msg"}}, Embedded: &inner})
		}
		data := msgtest.Build(m)
		pointAt(t, data, "__substg1.0_10090102", "__substg1.0_67890102")
		add("compressed RTF of attached messages", int64(n)*(int64(len(rtf))+raw), "decoded", data, nil, nil)
	}

	// The same compressed RTF in a TNEF stream (winmail.dat), the data
	// of 201 attachments: each attachment is the one stream, and each
	// TNEF stream's RTF body decompresses to 8 MiB.
	{
		tnef := msgtest.TNEF(msgtest.TNEFAttr(1, 0x00069003, msgtest.TNEFProps(
			msgtest.TNEFProp{ID: 0x0037, Value: "winmail"},
			msgtest.TNEFProp{ID: 0x1009, Value: rtf})))
		n := int(want/raw) + 1
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "TNEF"}, {ID: 0x6789, Value: tnef}}}
		for range n {
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
				{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "winmail.dat"},
				{ID: 0x370E, Value: "application/ms-tnef"}, {ID: 0x3701, Value: []byte{0}}}})
		}
		data := msgtest.Build(m)
		pointAt(t, data, "__substg1.0_37010102", "__substg1.0_67890102")
		add("compressed RTF in TNEF attachments", int64(n)*(int64(len(tnef))+raw), "decoded", data, nil, nil)
	}

	// Outlook messages attached to each other nine deep, past MaxDepth:
	// each has a plain body, 25 recipients and 25 attachments that are
	// all one stream of 4 MiB of text. The first message spends either
	// limit before its attached message is reached.
	{
		text := amplifyText(2 << 20)
		data, streams := sharedMsg(t, text, 9, 25, 25, false)
		stands := int64(streams) * int64(2*len(text))
		for _, which := range []string{"decoded", "text"} {
			add("nested messages sharing one stream", stands, which, data, reading, nil)
		}
	}

	// The same nine deep, the attached message each one's first
	// attachment, so that the messages are read down to MaxDepth before
	// any spends the limit: each has a body, a recipient and 720
	// attachments that are one stream of 512 KiB.
	{
		text := amplifyText(128 << 10)
		data, streams := sharedMsg(t, text, 9, 1, 720, true)
		add("nested messages read deepest first", int64(streams)*int64(2*len(text)), "decoded", data, reading, nil)
	}

	// A message (.eml) whose second part is a message, eight deep, past
	// MaxDepth; each also has, after it, as a base64 attachment an Outlook message
	// whose body, 200 recipients and 200 attachments are one stream of
	// 512 KiB. The child extractor reads both, as gofast's does.
	{
		text := amplifyText(256 << 10)
		msg, streams := sharedMsg(t, text, 1, 200, 200, false)
		const levels = 8
		data := nestedEML(msg, levels)
		stands := int64(levels) * int64(streams) * int64(2*len(text))
		opts := func(l gofastcore.Limits) *gofastcore.Options {
			return &gofastcore.Options{Limits: l, Child: func(ctx context.Context, _, mime string, r io.ReaderAt, size int64, o *gofastcore.Options) (*gofastcore.Document, error) {
				if strings.HasPrefix(mime, "message/") || strings.HasPrefix(mime, "application/vnd.ms-outlook") {
					return gofastemail.Extract(ctx, r, size, o)
				}
				return nil, gofastcore.ErrUnsupported
			}}
		}
		for _, which := range []string{"decoded", "text"} {
			add("nested message/rfc822 with Outlook attachments", stands, which, data, opts, nil)
		}
	}

	// A body and 400 attachments whose streams state a size of 4 GiB in
	// a file of a few hundred KiB. A compound file reader refuses a
	// stream longer than the file: nothing is read, and nothing held;
	// that the streams cannot be read is reported.
	{
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Sizes"}, {ID: 0x1000, Value: "unreadable body"}}}
		for range 400 {
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
				{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "a.bin"}, {ID: 0x3701, Value: []byte("data")}}})
		}
		data := msgtest.Build(m)
		const size = 0xFFFFFE00
		n := declareSize(data, size, "__substg1.0_1000001F", "__substg1.0_37010102")
		add("streams stating 4 GiB", int64(n)*size, "decoded", data, nil, func(doc *gofastcore.Document) error {
			for _, b := range doc.Parts[0].Blocks {
				if strings.Contains(b.Text, "unreadable") {
					return fmt.Errorf("a body of 4 GiB read: %q", b.Text)
				}
			}
			for _, c := range doc.Children {
				if c.Source.Size > 0 {
					return fmt.Errorf("an attachment of %d bytes read", c.Source.Size)
				}
			}
			for _, w := range doc.Parts[0].Warnings {
				if w.Code == gofastcore.WarnInputRepaired && strings.Contains(w.Message, fmt.Sprintf("%d property streams cannot be read", n)) {
					return nil
				}
			}
			return errors.New("the streams that cannot be read are not reported")
		})
	}

	// A body, 400 recipients and 400 attachments whose streams each state
	// the size of the file, 2 MiB, and begin at a sector that the
	// allocation table chains to itself: 512 bytes stand for each.
	{
		text := amplifyText(1 << 20)
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Loop"}, {ID: 0x1000, Value: "b"}, {ID: 0x6789, Value: text}}}
		for range 400 {
			m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
				{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "a.txt"}, {ID: 0x3701, Value: []byte{0}}}})
		}
		data := msgtest.Build(m)
		size := int64(len(data) - 512)
		n := loopAt(t, data, "__substg1.0_6789001F", size, "__substg1.0_1000001F", "__substg1.0_3001001F", "__substg1.0_37010102")
		for _, which := range []string{"decoded", "text"} {
			add("streams looping on one sector", int64(n)*size, which, data, reading, nil)
		}
	}

	// 1,700 recipients whose property streams are one stream of 65,536
	// entries (1 MiB, the most read of one object): each is read, and
	// its fixed-length values kept, as often as it is named.
	{
		props := make([]byte, 8, 8+16*65536)
		for id := range 65536 {
			props = binary.LittleEndian.AppendUint32(props, uint32(id)<<16|0x0003)
			props = binary.LittleEndian.AppendUint32(props, 6)
			props = binary.LittleEndian.AppendUint64(props, uint64(id))
		}
		n := int(want/int64(len(props))) + 1
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Props"}, {ID: 0x6789, Value: props}}}
		for range n {
			m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
		}
		data := msgtest.Build(m)
		pointAt(t, data, "__properties_version1.0", "__substg1.0_67890102")
		add("recipients sharing one property stream", int64(n)*int64(len(props)), "decoded", data, nil, nil)
	}

	for _, c := range cases {
		limittest.Check(t, c)
	}
}

// lzfu returns compressed RTF ([MS-OXRTFCP]) of about n bytes, and the
// size it decompresses to, eight times as much: every item is a reference
// of two bytes to a run of 17 bytes of the dictionary, the longest one,
// eight to a control byte. Each refers to the dictionary half its length
// away from where it writes, never to the write position, which would end
// the data.
func lzfu(n int) ([]byte, int64) {
	groups := n / 17
	body := make([]byte, 0, groups*17+3)
	write := 207 // the length of the dictionary's initial text
	for range groups {
		body = append(body, 0xFF)
		for range 8 {
			ref := ((write+2048)&4095)<<4 | 15
			body = append(body, byte(ref>>8), byte(ref))
			write = (write + 17) & 4095
		}
	}
	end := write << 4
	body = append(body, 0x01, byte(end>>8), byte(end))
	raw := int64(groups) * 8 * 17
	head := make([]byte, 16)
	binary.LittleEndian.PutUint32(head[0:], uint32(len(body)+12))
	binary.LittleEndian.PutUint32(head[4:], uint32(raw))
	binary.LittleEndian.PutUint32(head[8:], 0x75465A4C) // "LZFu"
	return append(head, body...), raw
}

// amplifyText returns n characters of text in paragraphs.
func amplifyText(n int) string {
	const p = "Lorem ipsum dolor sit amet, consectetur adipiscing elit.\r\n\r\n"
	return strings.Repeat(p, n/len(p)+1)[:n]
}

// sharedMsg returns an Outlook message of the given number of messages,
// each attached to the one before, each with a plain body, recips
// recipients and attach attachments; the body, the recipients' names and
// the attachments' data of all of them are one stream holding text. The
// attached message is the last attachment, or with first the first. It
// returns as well how many streams are that one.
func sharedMsg(t *testing.T, text string, levels, recips, attach int, first bool) ([]byte, int) {
	var inner *msgtest.Msg
	for range levels {
		m := msgtest.Msg{Props: []msgtest.Prop{{ID: 0x0037, Value: "Shared"}, {ID: 0x1000, Value: "b"}}}
		for range recips {
			m.Recipients = append(m.Recipients, []msgtest.Prop{{ID: 0x3001, Value: "r"}})
		}
		if inner != nil && first {
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{{ID: 0x3707, Value: "inner.msg"}}, Embedded: inner})
		}
		for range attach {
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{
				{ID: 0x3705, Value: int32(1)}, {ID: 0x3707, Value: "a.txt"}, {ID: 0x3701, Value: []byte{0}}}})
		}
		if inner != nil && !first {
			m.Attachments = append(m.Attachments, msgtest.Attachment{Props: []msgtest.Prop{{ID: 0x3707, Value: "inner.msg"}}, Embedded: inner})
		}
		inner = &m
	}
	inner.Props = append(inner.Props, msgtest.Prop{ID: 0x6789, Value: text})
	data := msgtest.Build(*inner)
	n := 0
	for _, name := range []string{"__substg1.0_1000001F", "__substg1.0_3001001F", "__substg1.0_37010102"} {
		n += pointAt(t, data, name, "__substg1.0_6789001F")
	}
	return data, n
}

// nestedEML returns a message of the given depth: each level has a plain
// body, the next level as a message/rfc822 part, and the Outlook message
// msg as a base64 attachment.
func nestedEML(msg []byte, levels int) []byte {
	enc := base64.StdEncoding.EncodeToString(msg)
	var lines strings.Builder
	for i := 0; i < len(enc); i += 76 {
		lines.WriteString(enc[i:min(i+76, len(enc))])
		lines.WriteString("\r\n")
	}
	b64 := lines.String()
	inner := ""
	for level := levels; level >= 1; level-- {
		bnd := fmt.Sprintf("bnd%dx", level)
		var sb strings.Builder
		fmt.Fprintf(&sb, "From: level%d@example.com\r\nSubject: level %d\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n\r\n", level, level, bnd)
		fmt.Fprintf(&sb, "--%s\r\nContent-Type: text/plain\r\n\r\nLevel %d.\r\n", bnd, level)
		if inner != "" {
			fmt.Fprintf(&sb, "--%s\r\nContent-Type: message/rfc822\r\n\r\n%s", bnd, inner)
		}
		fmt.Fprintf(&sb, "--%s\r\nContent-Type: application/vnd.ms-outlook; name=\"level%d.msg\"\r\nContent-Transfer-Encoding: base64\r\n\r\n%s", bnd, level, b64)
		fmt.Fprintf(&sb, "--%s--\r\n", bnd)
		inner = sb.String()
	}
	return []byte(inner)
}

// entries calls fn with the offset of every directory entry with the
// given name.
func entries(data []byte, name string, fn func(at int)) {
	u := utf16Name(name)
	for i := 0; ; {
		j := bytes.Index(data[i:], u)
		if j < 0 {
			return
		}
		i += j
		if i%128 == 0 {
			fn(i)
		}
		i += len(u)
	}
}

// declareSize sets the size every directory entry with one of the names
// states, and returns how many it set.
func declareSize(data []byte, size uint64, names ...string) int {
	n := 0
	for _, name := range names {
		entries(data, name, func(at int) {
			binary.LittleEndian.PutUint64(data[at+120:], size)
			n++
		})
	}
	return n
}

// loopAt chains the first sector of the stream named to to itself in the
// allocation table, and makes every entry with one of the names from
// begin there and state the given size, the stream to's too. It returns
// how many entries named from it changed.
func loopAt(t *testing.T, data []byte, to string, size int64, from ...string) int {
	t.Helper()
	le := binary.LittleEndian
	at := bytes.Index(data, utf16Name(to))
	if at < 0 || at%128 != 0 {
		t.Fatalf("no entry %s", to)
	}
	start := le.Uint32(data[at+116:])
	fat := le.Uint32(data[76+4*(start/128):]) // the table's sector with start's entry
	le.PutUint32(data[512*(int(fat)+1)+4*int(start%128):], start)
	n := 0
	for _, name := range append([]string{to}, from...) {
		entries(data, name, func(at int) {
			le.PutUint32(data[at+116:], start)
			le.PutUint64(data[at+120:], uint64(size))
			if name != to {
				n++
			}
		})
	}
	return n
}

// limitWarned reports whether doc or a document in it has a
// limit.exceeded warning other than the one for the depth of embedded
// documents.
func limitWarned(doc *gofastcore.Document) bool {
	found := false
	doc.Walk(func(d *gofastcore.Document, _ int) bool {
		for _, w := range d.AllWarnings() {
			if w.Code == gofastcore.WarnLimitExceeded && !strings.Contains(w.Message, "Limits.MaxDepth") {
				found = true
			}
		}
		return !found
	})
	return found
}
