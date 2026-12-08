package gofastemail

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
)

// Each body block and header block of these messages stands where its
// place says: the bytes there, decoded, hold its words; and every block
// has a place.
func TestBlockPlaces(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte("Première ligne du message.\n\nDeuxième paragraphe, avec des accents: é à ç.\n"))
	cases := map[string]string{
		"qp": "Subject: =?utf-8?q?R=C3=A9union?=\r\n =?utf-8?q?_de_l=27=C3=A9quipe?=\r\nFrom: a@b\r\nTo: c@d\r\nContent-Type: text/plain; charset=utf-8\r\n" +
			"Content-Transfer-Encoding: quoted-printable\r\n\r\nBonjour =C3=A0 tous,\r\n\r\nLa r=C3=A9union est d=C3=A9plac=C3=A9e =\r\nau jeudi, sall=\r\ne 4.  \r\n\r\n-- \r\nMarie\r\n",
		"base64 in multipart": "Subject: Report\nFrom: a@b\nContent-Type: multipart/mixed; boundary=X\n\npreamble\n--X\nContent-Type: multipart/alternative; boundary=Y\n\n--Y\n" +
			"Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: base64\n\n" + b64[:30] + "\n" + b64[30:] + "\n--Y\nContent-Type: text/html\n\n<p>x</p>\n--Y--\n" +
			"--X\nContent-Type: image/png\nContent-Transfer-Encoding: base64\n\niVBORw0KGgo=\n--X--\n",
		"flowed quotes": "Subject: Re: plan\nFrom: a@b\nContent-Type: text/plain; format=flowed; charset=windows-1252\n\n> Le plan est pr\xeat \n> pour lundi.\n>> Merci beaucoup.\n\nTr\xe8s bien, \nmerci.\n",
		"bom":           "\xEF\xBB\xBFSubject: Hello\nFrom: a@b\n\nFirst line.\nSecond line.\n\nLast paragraph.\n",
	}
	for name, msg := range cases {
		data := []byte(msg)
		checked := checkSpans(t, name, func() {
			doc, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			checkHeaderPlaces(t, name, data, doc)
			for _, b := range doc.Parts[0].Blocks {
				if b.Loc.Length == 0 && b.Text != "" {
					t.Errorf("%s: %s %q has no place", name, b.Kind, b.Text)
				}
			}
		})
		if checked == 0 {
			t.Errorf("%s: no body block was checked", name)
		}
	}
}

// In a mailbox, a quoted ">From " line is unquoted, and the blocks after
// it stand a byte further on in the file for each; the headers note
// begins at the "From " line.
func TestMailboxPlaces(t *testing.T) {
	box := "From a@b Mon Jan  1 00:00:00 2026\nSubject: One\nFrom: a@b\nX-Mailer: m\n\n>From the start.\n>>From two.\n\nAfter the quoting.\n\n" +
		"From c@d Tue Jan  2 00:00:00 2026\nSubject: Two\nFrom: c@d\n\nSecond message.\n"
	data := []byte(box)
	checkSpans(t, "mbox", func() {
		doc, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
		if err != nil {
			t.Fatal(err)
		}
		checkHeaderPlaces(t, "mbox", data, doc)
		// ">From the start." is unquoted, and ">>From two." to a quote
		// of one level: their places leave out the quoting's ">" and keep
		// the quote's.
		want := map[string]string{
			"From the start.":    "From the start.",
			"From two.":          ">From two.",
			"After the quoting.": "After the quoting.",
			"Second message.":    "Second message.",
		}
		for _, p := range doc.Parts {
			for _, b := range p.Blocks {
				if w, ok := want[b.Text]; ok {
					if got := box[b.Loc.Offset : b.Loc.Offset+b.Loc.Length]; got != w {
						t.Errorf("%q stands at %q", b.Text, got)
					}
					delete(want, b.Text)
				}
				if b.Attrs[gofastcore.AttrNoteType] == NoteHeaders && !strings.HasPrefix(box[b.Loc.Offset:], "From ") {
					t.Errorf("the headers note begins at %q", box[b.Loc.Offset:b.Loc.Offset+10])
				}
			}
		}
		for w := range want {
			t.Errorf("no block %q", w)
		}
	})
}

// FuzzPlaces: whatever the message, every body block and header block
// stands where its place says.
func FuzzPlaces(f *testing.F) {
	f.Add([]byte("Subject: =?utf-8?q?a?=\r\n =?utf-8?q?b?=\r\nFrom: a\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nx=C3=A9y =\r\nz\r\n\r\nw\r\n"))
	f.Add([]byte("From: a\nContent-Transfer-Encoding: base64\n\nUHJlbWnDqHJl\nIGxpZ25lLgoKRGV1eA==\n"))
	f.Add([]byte("From a Mon\nSubject: s\n\n>From x\n\nFrom b Tue\nSubject: t\n\ny\n"))
	f.Add([]byte("From: a\nContent-Type: multipart/mixed; boundary=b\n\npre\n--b\nContent-Type: text/plain; charset=windows-1252; format=flowed\n\n> a \n> b\xe9\n\nc\n--b--\nepi\n"))
	f.Add([]byte("\xEF\xBB\xBFSubject: x\n\ny\r\n\x0b\x0cz\u2028w\ufb01\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		checkSpans(t, "fuzz", func() {
			doc, err := (&Extractor{MaxMessageBytes: 1 << 20}).Extract(context.Background(), bytes.NewReader(data), int64(len(data)),
				&gofastcore.Options{Limits: gofastcore.Limits{MaxDecodedBytes: 4 << 20, MaxTextBytes: 4 << 20}})
			if err == nil {
				checkHeaderPlaces(t, "fuzz", data, doc)
			}
		})
	})
}
