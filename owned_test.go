package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"testing"

	gofastcore "github.com/go-fast-docs/go-fast-core"
	gofastemail "github.com/go-fast-docs/go-fast-email"
)

// TestOwnedChildren: an attachment decoded into a buffer of its own
// (base64, quoted-printable) is handed to the child extractor as bytes it
// may keep (gofastcore.OwnedBytes), so that go-fast-pdf reads an attached
// PDF without a second copy; one that is a slice of the message (8bit),
// whose buffer goes back to a pool, is not.
func TestOwnedChildren(t *testing.T) {
	const msg = "From: a@example.com\r\nSubject: s\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=B\r\n\r\n" +
		"--B\r\nContent-Type: text/plain\r\n\r\nBody.\r\n" +
		"--B\r\nContent-Type: application/pdf; name=a.pdf\r\nContent-Disposition: attachment; filename=a.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjcgYQ==\r\n" +
		"--B\r\nContent-Type: text/csv; name=b.csv\r\nContent-Disposition: attachment; filename=b.csv\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\na,b=3D\r\n" +
		"--B\r\nContent-Type: text/csv; name=c.csv\r\nContent-Disposition: attachment; filename=c.csv\r\nContent-Transfer-Encoding: 8bit\r\n\r\nc,d\r\n" +
		"--B--\r\n"
	owned := map[string]bool{}
	opts := &gofastcore.Options{Child: func(_ context.Context, name, _ string, r io.ReaderAt, size int64, _ *gofastcore.Options) (*gofastcore.Document, error) {
		b, ok := gofastcore.BytesOf(r, size)
		owned[name] = ok
		if ok && name == "a.pdf" && string(b) != "%PDF-1.7 a" {
			t.Errorf("a.pdf: %q", b)
		}
		return nil, gofastcore.ErrUnsupported
	}}
	extract(t, msg, opts)
	for name, want := range map[string]bool{"a.pdf": true, "b.csv": true, "c.csv": false} {
		if got, seen := owned[name]; !seen || got != want {
			t.Errorf("%s: handed over as owned %v (seen %v), want %v", name, got, seen, want)
		}
	}
}

// TestOwnedOutlook: a file read out of an Outlook message's compound file
// is a buffer of its own; one in a TNEF stream is owned when the stream
// is: decoded from base64, but not a slice of an 8bit part.
func TestOwnedOutlook(t *testing.T) {
	pdfOwned := func(data []byte) (owned, seen bool) {
		t.Helper()
		opts := &gofastcore.Options{Child: func(ctx context.Context, name, mime string, r io.ReaderAt, size int64, co *gofastcore.Options) (*gofastcore.Document, error) {
			if mime == "application/pdf" {
				_, owned = gofastcore.BytesOf(r, size)
				seen = true
			}
			if mime == "application/vnd.ms-outlook" {
				return gofastemail.Extract(ctx, r, size, co)
			}
			return nil, gofastcore.ErrUnsupported
		}}
		if _, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts); err != nil {
			t.Fatal(err)
		}
		return
	}
	if owned, seen := pdfOwned(outlookMessage()); !seen || !owned {
		t.Errorf("Outlook message: the PDF handed over as owned %v (seen %v)", owned, seen)
	}
	winmail := func(cte string, body []byte) []byte {
		return []byte("From: a@example.com\r\nSubject: s\r\nMIME-Version: 1.0\r\n" +
			"Content-Type: multipart/mixed; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nBody.\r\n" +
			"--B\r\nContent-Type: application/ms-tnef; name=winmail.dat\r\nContent-Transfer-Encoding: " + cte + "\r\n\r\n" +
			string(body) + "\r\n--B--\r\n")
	}
	if owned, seen := pdfOwned(winmail("base64", []byte(base64.StdEncoding.EncodeToString(winmailDat())))); !seen || !owned {
		t.Errorf("TNEF in base64: the PDF handed over as owned %v (seen %v)", owned, seen)
	}
	if owned, seen := pdfOwned(winmail("binary", winmailDat())); !seen || owned {
		t.Errorf("TNEF in a binary part: the PDF handed over as owned %v (seen %v), want not owned", owned, seen)
	}
}
