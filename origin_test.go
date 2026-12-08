package gofastemail_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	gofastemail "github.com/go-fast-docs/go-fast-email"
)

// Every embedded document says where it stands in the message: the
// message's part, and the bytes of its MIME part's body in the file; an
// Outlook attachment its storage. The block of a picture the message
// shows names its document.
func TestChildOrigins(t *testing.T) {
	const pic = "iVBORw0KGgo="
	const pdf = "JVBERi0xLjQK"
	eml := "From: a@example.com\r\nSubject: S\r\nContent-Type: multipart/related; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain\r\n\r\nHello.\r\n" +
		"--b\r\nContent-Type: image/png\r\nContent-ID: <p1>\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pic + "\r\n" +
		"--b\r\nContent-Type: application/pdf; name=r.pdf\r\nContent-Disposition: attachment; filename=r.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n" +
		"--b--\r\n"
	doc, err := gofastemail.Extract(context.Background(), strings.NewReader(eml), int64(len(eml)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Children) != 2 {
		t.Fatalf("%d children", len(doc.Children))
	}
	for i, want := range []string{pic, pdf} {
		o := doc.Children[i].Source.Origin
		if o == nil || o.Part != 1 {
			t.Fatalf("child %d: origin %+v", i+1, o)
		}
		if got := eml[o.Loc.Offset : o.Loc.Offset+o.Loc.Length]; !strings.HasPrefix(got, want) {
			t.Errorf("child %d stands at %q", i+1, got)
		}
	}
	var picture *gofastcore.Block
	for i, b := range doc.Parts[0].Blocks {
		if b.Kind == gofastcore.KindImage {
			picture = &doc.Parts[0].Blocks[i]
		}
	}
	if picture == nil || picture.Attrs[gofastcore.AttrChild] != "1" {
		t.Errorf("the picture's block does not name its document: %+v", picture)
	}
	// Separated, each child is traced to the message.
	sep := doc.Separate()
	if len(sep) != 3 || sep[2].Source.Origin.Path != "2" || sep[2].Source.Origin.Loc.Length == 0 {
		t.Errorf("separate: %d documents, %+v", len(sep), sep[len(sep)-1].Source.Origin)
	}

	// An Outlook message: an attachment stands in its storage.
	data := outlookMessage()
	mdoc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	attached := 0
	for _, c := range mdoc.Children {
		o := c.Source.Origin
		if o == nil || o.Part != 1 {
			t.Errorf("%q: origin %+v", c.Source.Name, o)
			continue
		}
		if strings.HasPrefix(o.Loc.Path, "__attach_version1.0_#") {
			attached++
		}
	}
	if attached < 5 {
		t.Errorf("%d attachments placed in their storage", attached)
	}
}
