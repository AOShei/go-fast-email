package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
)

// liveHeap collects garbage and returns the heap that is still in use:
// what is reachable, whenever garbage happens to be collected, so that a
// bound on it is not flaky.
func liveHeap() uint64 {
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// TestMessageBytesReleased: the bytes of a message larger than the pooled
// buffers are not held once nothing still to be read is in them. While
// the last part of a message is handed on, decoded from base64, and after
// a text body's blocks are made, the heap holds what was made of the
// message, not the message besides. The heap is measured inside the
// child extractor, which an attachment read last is handed to; before,
// the message's bytes were held until the reading ended, beside its text
// or its decoded attachment.
func TestMessageBytesReleased(t *testing.T) {
	const n = 32 << 20
	// Paragraphs of 64 KiB, so that the blocks cost little besides their
	// text.
	para := strings.Repeat(strings.Repeat("word ", 15)+"words\n", 64<<10/96)
	text := strings.Repeat(para+"\n", n/len(para))
	// message is a message of parts in multipart/mixed, each given as a
	// header and a body; part makes one.
	message := func(boundary string, parts ...string) string {
		var b strings.Builder
		b.WriteString("From: a@example.org\nSubject: s\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=" + boundary + "\n\n")
		for _, p := range parts {
			b.WriteString("--" + boundary + "\n" + p + "\n")
		}
		b.WriteString("--" + boundary + "--\n")
		return b.String()
	}
	attachment := func(data []byte) string {
		return "Content-Type: application/octet-stream\nContent-Disposition: attachment; filename=last.bin\nContent-Transfer-Encoding: base64\n\n" +
			base64.StdEncoding.EncodeToString(data)
	}
	body := "Content-Type: text/plain; charset=utf-8\n\n"
	cases := []struct {
		name string
		msg  string
	}{
		{"base64 attachment read last", message("b", body+"See the attachment.", attachment(bytes.Repeat([]byte{0xA5}, n)))},
		{"text body, then an attachment", message("b", body+text, attachment([]byte("small")))},
		{"message attached last", message("b", body+"Forwarded.", "Content-Type: message/rfc822\n\n"+message("c", body+text, attachment([]byte("small"))))},
	}
	// What the heap may hold when last.bin is handed on, besides what it
	// held before: the text's blocks, or the attachment decoded (n bytes
	// either way), and a margin for the reading's own memory. The message
	// is more than n bytes besides.
	const bound = n + 8<<20
	for _, c := range cases {
		data := []byte(c.msg)
		var held uint64
		seenLast := false
		opts := &gofastcore.Options{Child: func(ctx context.Context, name, mime string, r io.ReaderAt, size int64, o *gofastcore.Options) (*gofastcore.Document, error) {
			if strings.HasPrefix(mime, "message/") {
				return gofastemail.Extract(ctx, r, size, o)
			}
			if name == "last.bin" {
				seenLast = true
				held = liveHeap()
				// What is handed on is held while it is read.
				var b [1]byte
				r.ReadAt(b[:], 0)
			}
			return nil, gofastcore.ErrUnsupported
		}}
		base := liveHeap()
		doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !seenLast {
			t.Fatalf("%s: last.bin was not handed on", c.name)
		}
		held -= min(held, base)
		t.Logf("%s: message of %.1f MiB, %.1f MiB held when its last part is handed on", c.name, float64(len(data))/(1<<20), float64(held)/(1<<20))
		if held > bound {
			t.Errorf("%s: %.1f MiB held when the last part is handed on, more than %.1f MiB: the message's bytes (%.1f MiB) are still held",
				c.name, float64(held)/(1<<20), float64(bound)/(1<<20), float64(len(data))/(1<<20))
		}
		runtime.KeepAlive(doc)
		runtime.KeepAlive(data)
	}
	runtime.KeepAlive(text)
}
