package gofastemail_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/go-fast-docs/go-fast-core/cfb"
	gofastemail "github.com/go-fast-docs/go-fast-email"
)

// The blocks of an Outlook message's plain body have their places: the
// bytes of the body's stream, named by its path in the compound file
// (as the file names it), which decode to the block's text.
func TestMsgBodyPlaces(t *testing.T) {
	data := outlookMessage()
	doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := cfb.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	placed := 0
	for _, p := range doc.Parts {
		for _, b := range p.Blocks {
			if b.Loc.Path == "" {
				continue
			}
			placed++
			s, err := f.Open(strings.Split(b.Loc.Path, "/")...)
			if err != nil {
				t.Fatalf("%q: stream %q: %v", b.Text, b.Loc.Path, err)
			}
			raw := make([]byte, b.Loc.Length)
			if _, err := s.ReadAt(raw, b.Loc.Offset); err != nil || len(raw)%2 != 0 {
				t.Fatalf("%q: bytes at %+v: %v", b.Text, b.Loc, err)
			}
			u := make([]uint16, len(raw)/2)
			for i := range u {
				u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
			}
			if got := strings.TrimSpace(string(utf16.Decode(u))); got != b.Text {
				t.Errorf("%q: its place holds %q", b.Text, got)
			}
			if !strings.HasSuffix(b.Loc.Path, "__substg1.0_1000001F") {
				t.Errorf("%q: path %q", b.Text, b.Loc.Path)
			}
		}
	}
	// "Hello Bob," and "The report is attached."; the message attached is
	// a document of its own, placed in its own bytes.
	if placed != 2 {
		t.Errorf("%d blocks placed, want 2", placed)
	}
}
