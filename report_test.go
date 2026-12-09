package gofastemail_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email"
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
