package gofastemail_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
)

// FuzzExtract feeds arbitrary bytes to Extract. Whatever the input, the
// call must return a valid document or an error that wraps one of the
// shared errors; it must not panic, hang or exhaust memory.
func FuzzExtract(f *testing.F) {
	for _, s := range seeds() {
		f.Add([]byte(s))
	}
	// An Outlook message: the fuzzer changes the compound file, the
	// property streams and the compressed RTF.
	f.Add(outlookMessage())
	// A message with a winmail.dat, not encoded, so that the fuzzer
	// changes the TNEF stream directly.
	f.Add(append([]byte("From: a\nContent-Type: application/ms-tnef\n\n"), winmailDat()...))
	// A calendar and a contact list.
	f.Add([]byte(calendar))
	f.Add([]byte(invitation))
	f.Add([]byte(contacts))
	f.Add([]byte("BEGIN:VCARD\nN;CHARSET=ISO-8859-1;QUOTED-PRINTABLE:M=FC;=\nJ\nPHOTO:data:image/gif;base64,R0lGODdh\nEND:VCARD"))
	// Pictures shown in a message, with a description and without.
	f.Add([]byte("From: a\nContent-Type: multipart/mixed; boundary=b\n\n--b\n\nx\n--b\nContent-Type: image/gif\nContent-Description: =?utf-8?q?un_plan=C3=A9?=\nContent-Transfer-Encoding: base64\n\nR0lGODdh\n--b\nContent-Type: image/png\n\ny\n--b--\n"))
	e := &gofastemail.Extractor{MaxMessageBytes: 1 << 20}
	f.Fuzz(func(t *testing.T, data []byte) {
		// An input that takes seconds is a bug: crash the worker, so that
		// the fuzzer keeps the input.
		timer := time.AfterFunc(5*time.Second, func() { panic("Extract took more than 5s") })
		defer timer.Stop()
		var got []seen
		opts := &gofastcore.Options{Child: dispatcher(&got), Limits: gofastcore.Limits{MaxDecodedBytes: 4 << 20, MaxTextBytes: 4 << 20}}
		doc, err := e.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts)
		checkOutcome(t, doc, err)

		// The same input with no image blocks asked for: the outcome is
		// as sound, there is no image block, and the descriptions of the
		// pictures are the notes of type attribute, in the same order
		// (unless a budget cut either document: an image block with no
		// text costs what no block does not).
		got = got[:0]
		none := *opts
		none.Images = gofastcore.ImagesNone
		bare, bareErr := e.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), &none)
		checkOutcome(t, bare, bareErr)
		if (err == nil) != (bareErr == nil) {
			t.Fatalf("with images: %v; with ImagesNone: %v", err, bareErr)
		}
		if err != nil {
			return
		}
		var described, notes []string
		for _, p := range doc.Parts {
			for _, b := range p.Blocks {
				if b.Kind == gofastcore.KindImage && b.Text != "" {
					described = append(described, b.Text)
				}
			}
		}
		for _, p := range bare.Parts {
			for _, b := range p.Blocks {
				switch {
				case b.Kind == gofastcore.KindImage:
					t.Fatalf("an image block with ImagesNone: %+v", b)
				case b.Kind == gofastcore.KindNote && b.Attrs[gofastcore.AttrNoteType] == gofastcore.NoteAttribute:
					if b.Text == "" || b.Attrs["attribute"] != "Content-Description" || len(b.Attrs) != 2 {
						t.Fatalf("note of type attribute: %+v", b)
					}
					notes = append(notes, b.Text)
				}
			}
		}
		if hasWarning(doc, gofastcore.WarnLimitExceeded) || hasWarning(bare, gofastcore.WarnLimitExceeded) {
			return
		}
		if fmt.Sprintf("%q", described) != fmt.Sprintf("%q", notes) {
			t.Fatalf("descriptions of the image blocks %q, notes with ImagesNone %q", described, notes)
		}
	})
}

// seeds are the messages of the tests, for the fuzzers.
func seeds() []string {
	return []string{"", simple, alternative, mailbox, "From: a\n\nb", "From x\nFrom: a\n\nb\n\nFrom y\n\nc",
		"From: a\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: message/rfc822\n\nFrom: c\n\nd\n--b--\n",
		"From: a\nContent-Type: text/plain; format=flowed; delsp=yes; charset*=utf-8''x\nContent-Transfer-Encoding: quoted-printable\n\n> a =\n b=3D\n-- \nsig",
		bounce("message/delivery-status", "", bounceStatus),
		bounce("message/global-delivery-status", "", "Reporting-MTA: dns; a\r\nnot a field\r\n\r\n  indented\r\nFrom x\r\n\r\nAction: failed\r\n")}
}

func checkOutcome(t *testing.T, doc *gofastcore.Document, err error) {
	t.Helper()
	if err != nil {
		for _, shared := range []error{gofastcore.ErrMalformed, gofastcore.ErrUnsupported, gofastcore.ErrLimitExceeded, gofastcore.ErrNoPartsSelected} {
			if errors.Is(err, shared) {
				return
			}
		}
		t.Fatalf("error wraps no shared error: %v", err)
	}
	if doc == nil {
		t.Fatal("no document and no error")
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	onceEach(t, "document", doc.Warnings)
	for i := range doc.Parts {
		onceEach(t, fmt.Sprintf("part %d", i+1), doc.Parts[i].Warnings)
		for _, b := range doc.Parts[i].Blocks {
			if l := b.Loc; l.Offset < 0 || l.Length < 0 || l.Offset+l.Length > doc.Source.Size {
				t.Fatalf("part %d: %s at %d+%d, past the %d bytes of the file", i+1, b.Kind, l.Offset, l.Length, doc.Source.Size)
			}
		}
	}
}
