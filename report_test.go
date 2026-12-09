package gofastemail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

// bounceStatus and bounceHeaders are the delivery status report and the
// returned message's header of a bounce (RFC 3464, RFC 6522).
const bounceStatus = "Reporting-MTA: dns; mail.example.com\r\n" +
	"Arrival-Date: Tue, 8 Dec 2026 09:59:58 +0100\r\n" +
	"\r\n" +
	"Final-Recipient: rfc822; nobody@example.org\r\n" +
	"Action: failed\r\n" +
	"Status: 5.1.1\r\n" +
	"Diagnostic-Code: smtp; 550 5.1.1 <nobody@example.org>: Recipient address\r\n" +
	"    rejected: User unknown\r\n" +
	"\r\n" +
	"Final-Recipient: rfc822; other@example.org\r\n" +
	"Action: delayed\r\n" +
	"Status: 4.4.1\r\n"

const bounceHeaders = "Return-Path: <sender@example.com>\r\n" +
	"From: Sender <sender@example.com>\r\n" +
	"To: nobody@example.org, other@example.org\r\n" +
	"Subject: =?UTF-8?Q?R=C3=A9union_demain?=\r\n" +
	"Date: Tue, 8 Dec 2026 09:59:58 +0100\r\n" +
	"Message-ID: <orig-1@example.com>\r\n"

// bounce is a bounce whose report part has the content type ct, the
// transfer encoding cte and the body status.
func bounce(ct, cte, status string) string {
	enc := ""
	if cte != "" {
		enc = "Content-Transfer-Encoding: " + cte + "\r\n"
	}
	return "From: Mail Delivery System <MAILER-DAEMON@example.com>\r\n" +
		"To: sender@example.com\r\n" +
		"Subject: Undelivered Mail Returned to Sender\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=B\r\n" +
		"\r\n" +
		"--B\r\nContent-Type: text/plain\r\n\r\nYour message could not be delivered.\r\n" +
		"--B\r\nContent-Type: " + ct + "\r\n" + enc + "\r\n" + status + "\r\n" +
		"--B\r\nContent-Type: text/rfc822-headers\r\n\r\n" + bounceHeaders + "\r\n" +
		"--B--\r\n"
}

// TestBounceReport: the parts of a delivery report, message/delivery-status
// and text/rfc822-headers, are read by the library itself, with or without
// a Child, and never handed to the caller's Child: the report's groups of
// fields as a paragraph each, "Name: value" a line, with every field in
// the metadata; the returned header as a message's header is read. Each
// block's Loc is the bytes of its fields in the part's body.
func TestBounceReport(t *testing.T) {
	msg := bounce("message/delivery-status", "", bounceStatus)
	var got []seen
	for _, opts := range []*gofastcore.Options{nil, {Child: dispatcher(&got)}} {
		doc := extract(t, msg, opts)
		equal(t, "message", texts(&doc.Parts[0]), []string{
			"heading: Undelivered Mail Returned to Sender",
			"paragraph: From: Mail Delivery System <MAILER-DAEMON@example.com>\nTo: sender@example.com\nAttachments: (message/delivery-status)",
			"paragraph: Your message could not be delivered.",
		})
		for _, w := range doc.AllWarnings() {
			if strings.HasPrefix(w.Code, "child.") {
				t.Errorf("warning %+v", w)
			}
		}
		if len(doc.Children) != 2 {
			t.Fatalf("%d children", len(doc.Children))
		}
		ds := doc.Children[0]
		if ds.Source.Format != "eml" || ds.Source.MIME != "message/delivery-status" || len(ds.Parts) != 1 || ds.Parts[0].Kind != gofastcore.PartMessage {
			t.Fatalf("delivery status %+v", ds.Source)
		}
		equal(t, "delivery status", texts(&ds.Parts[0]), []string{
			"paragraph: Reporting-MTA: dns; mail.example.com\nArrival-Date: Tue, 8 Dec 2026 09:59:58 +0100",
			"paragraph: Final-Recipient: rfc822; nobody@example.org\nAction: failed\nStatus: 5.1.1\nDiagnostic-Code: smtp; 550 5.1.1 <nobody@example.org>: Recipient address    rejected: User unknown",
			"paragraph: Final-Recipient: rfc822; other@example.org\nAction: delayed\nStatus: 4.4.1",
		})
		body := msg[ds.Source.Origin.Loc.Offset:]
		for i, want := range []string{
			"Reporting-MTA: dns; mail.example.com\r\nArrival-Date: Tue, 8 Dec 2026 09:59:58 +0100",
			"Final-Recipient: rfc822; nobody@example.org\r\nAction: failed\r\nStatus: 5.1.1\r\nDiagnostic-Code: smtp; 550 5.1.1 <nobody@example.org>: Recipient address\r\n    rejected: User unknown",
			"Final-Recipient: rfc822; other@example.org\r\nAction: delayed\r\nStatus: 4.4.1",
		} {
			l := ds.Parts[0].Blocks[i].Loc
			if got := body[l.Offset : l.Offset+l.Length]; got != want {
				t.Errorf("block %d stands at %q", i, got)
			}
		}
		extra := ds.Metadata.Extra
		if extra["status"] != "5.1.1\n4.4.1" || extra["reporting-mta"] != "dns; mail.example.com" || extra["final-recipient"] != "rfc822; nobody@example.org\nrfc822; other@example.org" {
			t.Errorf("metadata %q", extra)
		}

		// The returned header: read as a message's header is.
		rh := doc.Children[1]
		if rh.Source.Format != "eml" || rh.Source.MIME != "text/rfc822-headers" || rh.Metadata.Title != "Réunion demain" {
			t.Fatalf("returned header %+v %+v", rh.Source, rh.Metadata)
		}
		alone := extract(t, bounceHeaders, nil)
		equal(t, "returned header", texts(&rh.Parts[0]), texts(&alone.Parts[0]))
		for i := range rh.Parts[0].Blocks {
			if rh.Parts[0].Blocks[i].Loc != alone.Parts[0].Blocks[i].Loc {
				t.Errorf("block %d: Loc %+v, as a message %+v", i, rh.Parts[0].Blocks[i].Loc, alone.Parts[0].Blocks[i].Loc)
			}
		}
		if rh.Metadata.Extra["return-path"] != "<sender@example.com>" || rh.Parts[0].Blocks[1].Attrs[gofastemail.AttrRole] != gofastemail.RoleHeaders {
			t.Errorf("returned header %q %+v", rh.Metadata.Extra, rh.Parts[0].Blocks)
		}
	}
	for _, s := range got {
		if s.mime != "text/plain" {
			t.Errorf("the caller's Child was given %q", s.mime)
		}
	}
}

// TestBounceReportForms: the UTF-8 forms (RFC 6533), a report in base64
// (its places are in the decoded bytes, as any embedded document's are),
// and a report with a field with no value, written with its name, and
// lines that are not fields, which are kept as text.
func TestBounceReportForms(t *testing.T) {
	status := "Reporting-MTA: dns; mail.example.com\r\n\r\nFinal-Recipient: utf-8; élise@example.org\r\nAction: failed\r\nStatus: 5.1.1\r\n"
	doc := extract(t, bounce("message/global-delivery-status", "", status), nil)
	if c := doc.Children[0]; c.Source.MIME != "message/global-delivery-status" || c.Metadata.Extra["final-recipient"] != "utf-8; élise@example.org" {
		t.Errorf("global %+v %q", c.Source, c.Metadata.Extra)
	}

	enc := base64.StdEncoding.EncodeToString([]byte(bounceStatus))
	doc = extract(t, bounce("message/delivery-status", "base64", enc), nil)
	c := doc.Children[0]
	if len(c.Parts) != 1 || len(c.Parts[0].Blocks) != 3 {
		t.Fatalf("base64 %+v", c.Parts)
	}
	for _, b := range c.Parts[0].Blocks {
		if got := bounceStatus[b.Loc.Offset : b.Loc.Offset+b.Loc.Length]; !strings.HasPrefix(got, b.Text[:strings.IndexByte(b.Text, ':')]) {
			t.Errorf("block %q stands at %q", b.Text, got)
		}
	}

	odd := "Reporting-MTA: dns; mail.example.com\r\nRemote-MTA:\r\nnot a field\r\nstill text\r\n\r\n  indented text\r\n\r\nAction: failed\r\n"
	doc = extract(t, bounce("message/delivery-status", "", odd), nil)
	c = doc.Children[0]
	equal(t, "odd", texts(&c.Parts[0]), []string{
		"paragraph: Reporting-MTA: dns; mail.example.com\nRemote-MTA:",
		"paragraph: not a field\nstill text",
		"paragraph: indented text",
		"paragraph: Action: failed",
	})
	if !c.Parts[0].Has(gofastcore.WarnInputRepaired) {
		t.Errorf("warnings %+v", c.Parts[0].Warnings)
	}
	body := bounce("message/delivery-status", "", odd)
	body = body[c.Source.Origin.Loc.Offset:]
	for i, want := range []string{"not a field\r\nstill text", "  indented text"} {
		l := c.Parts[0].Blocks[i+1].Loc
		if got := body[l.Offset : l.Offset+l.Length]; got != want {
			t.Errorf("text %d stands at %q", i, got)
		}
	}

	doc = extract(t, bounce("message/delivery-status", "", ""), nil)
	if c := doc.Children[0]; len(c.Parts) != 1 || !c.Parts[0].Has(gofastcore.WarnPartNoText) {
		t.Errorf("empty report %+v", c.Parts)
	}
}

// sameReport checks that got, a part of a delivery report read from an
// Outlook attachment, is what want, the same part read from a MIME
// message, is: format, media type, blocks with their Locs (offsets in the
// part's own bytes), metadata and warnings.
func sameReport(t *testing.T, what string, got, want *gofastcore.Document) {
	t.Helper()
	if got.Source.Format != want.Source.Format || got.Source.MIME != want.Source.MIME || got.Source.Size != want.Source.Size {
		t.Errorf("%s: source %+v, from a MIME message %+v", what, got.Source, want.Source)
	}
	if len(got.Parts) != 1 || len(want.Parts) != 1 {
		t.Fatalf("%s: %d parts, from a MIME message %d", what, len(got.Parts), len(want.Parts))
	}
	if !reflect.DeepEqual(got.Parts[0], want.Parts[0]) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", what, got.Parts[0], want.Parts[0])
	}
	if !reflect.DeepEqual(got.Metadata, want.Metadata) {
		t.Errorf("%s: metadata %+v, from a MIME message %+v", what, got.Metadata, want.Metadata)
	}
	if len(got.Children) != 0 {
		t.Errorf("%s: %d children", what, len(got.Children))
	}
}

// TestBounceReportMsg: in an Outlook message, and in a TNEF stream, an
// attachment whose media type (PR_ATTACH_MIME_TAG) is a part of a
// delivery report is read by the library itself, as in a MIME message,
// with or without a Child, and never handed to the caller's Child: the
// same blocks, Locs, metadata and warnings as the same bytes give in a
// MIME message, the Locs offsets in the attachment's data, the document
// standing at the attachment's storage. Each is named on the
// Attachments: line as before.
func TestBounceReportMsg(t *testing.T) {
	status := "Reporting-MTA: dns; mail.example.com\r\n\r\nFinal-Recipient: utf-8; élise@example.org\r\nAction: failed\r\nStatus: 5.1.1\r\n"
	parts := []struct{ mime, data string }{
		{"message/delivery-status", bounceStatus},
		{"text/rfc822-headers", bounceHeaders},
		{"message/global-delivery-status", status},
		{"message/global-headers", bounceHeaders},
	}
	// What each part gives in a MIME message.
	var want []*gofastcore.Document
	for _, p := range parts {
		msg := "From: a@example.com\r\nContent-Type: multipart/report; report-type=delivery-status; boundary=B\r\n\r\n" +
			"--B\r\nContent-Type: " + p.mime + "\r\n\r\n" + p.data + "\r\n--B--\r\n"
		doc := extract(t, msg, nil)
		if len(doc.Children) != 1 || doc.Children[0].Source.Format != "eml" {
			t.Fatalf("%s from a MIME message: %+v", p.mime, doc.Children)
		}
		want = append(want, doc.Children[0])
	}

	var atts []msgtest.Attachment
	for i, p := range parts {
		props := []msgtest.Prop{{ID: 0x3705, Value: int32(1)}, {ID: 0x370E, Value: p.mime}, {ID: 0x3701, Value: []byte(p.data)}}
		if i == 0 {
			props = append(props, msgtest.Prop{ID: 0x3707, Value: "details.txt"})
		}
		atts = append(atts, msgtest.Attachment{Props: props})
	}
	data := msgtest.Build(msgtest.Msg{
		Props: []msgtest.Prop{
			{ID: 0x0037, Value: "Undeliverable: Réunion demain"},
			{ID: 0x0C1A, Value: "Mail Delivery System"},
			{ID: 0x5D01, Value: "MAILER-DAEMON@example.com"},
			{ID: 0x001A, Value: "REPORT.IPM.Note.NDR"},
			{ID: 0x1000, Value: "Your message could not be delivered."},
		},
		Attachments: atts,
	})
	var got []seen
	for _, opts := range []*gofastcore.Options{nil, {Child: dispatcher(&got)}} {
		doc, err := gofastemail.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), opts)
		if err != nil {
			t.Fatal(err)
		}
		checkDoc(t, doc)
		equal(t, "message", texts(&doc.Parts[0]), []string{
			"heading: Undeliverable: Réunion demain",
			"paragraph: From: Mail Delivery System <MAILER-DAEMON@example.com>\nAttachments: details.txt, (text/rfc822-headers), (message/global-delivery-status), (message/global-headers)",
			"paragraph: Your message could not be delivered.",
		})
		for _, w := range doc.AllWarnings() {
			if strings.HasPrefix(w.Code, "child.") {
				t.Errorf("warning %+v", w)
			}
		}
		if len(doc.Children) != len(parts) {
			t.Fatalf("%d children", len(doc.Children))
		}
		for i, p := range parts {
			c := doc.Children[i]
			if o := c.Source.Origin; o == nil || o.Part != 1 || o.Loc.Path != "__attach_version1.0_#"+strings.Repeat("0", 7)+string(rune('0'+i)) {
				t.Errorf("%s stands at %+v", p.mime, o)
			}
			if i == 0 && c.Source.Name != "details.txt" {
				t.Errorf("%s named %q", p.mime, c.Source.Name)
			}
			c.Source.Name, c.Source.Origin = want[i].Source.Name, want[i].Source.Origin
			sameReport(t, p.mime, c, want[i])
			for _, b := range c.Parts[0].Blocks {
				if l := b.Loc; l.Offset+l.Length > int64(len(p.data)) || l.Length == 0 {
					t.Errorf("%s: block %q at %+v, past the attachment's %d bytes", p.mime, b.Text, l, len(p.data))
				}
			}
		}
	}
	if len(got) != 0 {
		t.Errorf("the caller's Child was given %+v", got)
	}

	// In a TNEF stream (winmail.dat), whose attachments are read the
	// same way.
	w := msgtest.TNEF(
		msgtest.TNEFAttr(1, 0x00069003, msgtest.TNEFProps(msgtest.TNEFProp{ID: 0x0037, Value: "Undeliverable"})),
		msgtest.TNEFAttr(2, 0x00069002, make([]byte, 14)),
		msgtest.TNEFAttr(2, 0x0006800F, []byte(bounceStatus)),
		msgtest.TNEFAttr(2, 0x00069005, msgtest.TNEFProps(
			msgtest.TNEFProp{ID: 0x3705, Value: int32(1)},
			msgtest.TNEFProp{ID: 0x370E, Value: "message/delivery-status"},
		)),
	)
	msg := "From: a@example.com\nContent-Type: application/ms-tnef; name=\"winmail.dat\"\nContent-Transfer-Encoding: base64\n\n" +
		base64.StdEncoding.EncodeToString(w) + "\n"
	doc := extract(t, msg, nil)
	if len(doc.Children) != 1 || len(doc.Children[0].Children) != 1 {
		t.Fatalf("winmail.dat %+v", doc.Children)
	}
	c := doc.Children[0].Children[0]
	c.Source.Name, c.Source.Origin = want[0].Source.Name, want[0].Source.Origin
	sameReport(t, "in winmail.dat", c, want[0])
}
