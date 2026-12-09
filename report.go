package gofastemail

import (
	"bytes"
	"context"
	"io"
	"strings"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/rfc822"
	"github.com/go-fast-docs/go-fast-email/internal/clean"
)

// The parts of a delivery report (multipart/report, RFC 6522) this
// library reads itself: the report of a delivery status notification
// (RFC 3464; message/global-delivery-status is its UTF-8 form, RFC 6533)
// and the header of the message returned (text/rfc822-headers;
// message/global-headers, RFC 6533).
func isDeliveryStatus(mediatype string) bool {
	return mediatype == "message/delivery-status" || mediatype == "message/global-delivery-status"
}

func isReturnedHeaders(mediatype string) bool {
	return mediatype == "text/rfc822-headers" || mediatype == "message/global-headers"
}

// reportChild extracts a delivery status report or the header of a
// returned message as an embedded document, read by this library (see
// reportDocument) and not by the caller's Child. It goes through
// ExtractChild all the same, so that the depth limit and the budgets
// apply. attachment says whether it is named among the message's
// attachments, as any part of its media type was before this library read
// it. mime is the media type as it is handed on and named there, with
// the charset parameter of a text/ type.
func (r *reader) reportChild(m *message, name, mediatype, mime string, data []byte, attachment, owned bool) {
	if data == nil || m.cut {
		r.child(m, name, mime, data, attachment, owned)
		return
	}
	parent := r.opts.Child
	o := *r.opts
	o.Child = func(ctx context.Context, _, _ string, _ io.ReaderAt, _ int64, co *gofastcore.Options) (*gofastcore.Document, error) {
		co.Child = parent
		return r.e.reportDocument(ctx, mediatype, data, co)
	}
	r.add(m, o.ExtractChild(r.ctx, name, mime, bytes.NewReader(data), int64(len(data))), name, mime, attachment)
}

// reportDocument reads a part of a delivery report into a document of
// format eml with one part of kind message, its Loc offsets in data:
//
//   - the header of a returned message (text/rfc822-headers,
//     message/global-headers) as a message is read: its subject the
//     heading, the headers a mail program shows the headers block, every
//     field in the metadata;
//   - a delivery status report (message/delivery-status,
//     message/global-delivery-status), groups of header fields separated
//     by blank lines (the fields of the message, then those of each
//     recipient), as a paragraph a group, one "Name: value" a field, as
//     the note of the headers a mail program does not show writes them,
//     with every field in the metadata (a name given in several groups
//     with its values joined by "\n", in order).
func (e *Extractor) reportDocument(ctx context.Context, mediatype string, data []byte, opts *gofastcore.Options) (*gofastcore.Document, error) {
	ctx, text := gofastcore.WithTextBudget(ctx, opts.Limits)
	defer text.Close()
	ctx, dec := gofastcore.WithDecodeBudget(ctx, opts.Limits, DefaultMaxDecodedBytes)
	defer dec.Close()
	r := &reader{e: e, ctx: ctx, opts: opts, text: text, dec: dec}
	r.doc = gofastcore.New("eml")
	r.doc.Source = gofastcore.Source{Format: "eml", Name: opts.Name, MIME: mediatype, Size: int64(len(data))}
	m := &message{inline: true, def: e.Charset, placed: true}
	if isReturnedHeaders(mediatype) {
		r.message(m, data, 1, "")
	} else {
		m.what = "delivery report"
		r.deliveryStatus(m, data)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.doc.Parts = append(r.doc.Parts, m.part)
	return r.doc, nil
}

// deliveryStatus reads the groups of fields of a delivery status report
// into m.part (see reportDocument). A line that is neither a field nor the
// continuation of one is kept as text, with what follows it to the next
// blank line, in a paragraph of its own (input.repaired).
func (r *reader) deliveryStatus(m *message, data []byte) {
	m.part.Kind, m.part.Number = gofastcore.PartMessage, 1
	report := m.decoding()
	s := getScratch()
	defer putScratch(s)
	var all []headerText
	pos := 0
	for pos < len(data) && !m.cut && r.ctx.Err() == nil {
		rest := data[pos:]
		line, eol := rest, bytes.IndexByte(rest, '\n')
		if eol >= 0 {
			line = rest[:eol]
		}
		if blank(line) {
			// A blank line between groups.
			if eol < 0 {
				break
			}
			pos += eol + 1
			continue
		}
		var h rfc822.Header
		var at int
		var prob rfc822.Problems
		if line[0] != ' ' && line[0] != '\t' && !bytes.HasPrefix(line, []byte("From ")) {
			// ParseHeader skips a first line "From " (a mailbox's), and
			// lines that begin with white space before the first field:
			// here they are text.
			h, at, prob = s.ParseHeader(rest, r.e.maxHeader())
		}
		if len(h) == 0 {
			r.reportText(m, rest, pos)
			pos += groupEnd(rest)
			continue
		}
		// A line that is not a field ends the group, and is read as text
		// next, with its own warning.
		r.headerLimits(m, prob)
		lines := make([]string, 0, len(h))
		fields := make([]headerText, 0, len(h))
		for _, f := range h {
			d, c := rfc822.DecodeText(f.Value, report)
			m.cuts(c)
			name, v := clean.Line(f.Name), m.line(d)
			fields = append(fields, headerText{lowerKey(f.Name), name, v})
			if v == "" {
				// A field with no value is written, as stated.
				lines = append(lines, name+":")
			} else {
				lines = append(lines, name+": "+v)
			}
		}
		all = append(all, fields...)
		t := gofastcore.ExpandLigatures(strings.TrimSpace(strings.Join(lines, "\n")))
		if t != "" && r.take(m, gofastcore.BlockCost+len(t)) {
			b := gofastcore.Block{Kind: gofastcore.KindParagraph, Text: t}
			if start, end, ok := fieldSpan(h, fields, func(string) bool { return true }); ok {
				m.locate(&b, pos+start, pos+end)
			}
			m.part.Blocks = append(m.part.Blocks, b)
		}
		if prob.Truncated {
			// The rest of the group is not read, as the warning says.
			at = max(at, groupEnd(rest))
		}
		pos += at
	}
	r.doc.Metadata.Extra = joinFields(r.doc.Metadata.Extra, len(all), func(yield func(k, v string)) {
		for _, f := range all {
			yield(f.key, f.value)
		}
	})
	if len(m.part.Blocks) == 0 && !m.cut {
		m.warn(gofastcore.SeverityInfo, gofastcore.WarnPartNoText, "the delivery report has no text")
	}
	m.finish()
}

// blank reports whether a line holds nothing but white space.
func blank(line []byte) bool { return len(bytes.Trim(line, " \t\r")) == 0 }

// groupEnd returns the length of b to the end of its first blank line, or
// of all of it if it has none.
func groupEnd(b []byte) int {
	for pos := 0; pos < len(b); {
		eol := bytes.IndexByte(b[pos:], '\n')
		if eol < 0 {
			return len(b)
		}
		if blank(b[pos : pos+eol]) {
			return pos + eol + 1
		}
		pos += eol + 1
	}
	return len(b)
}

// reportText adds the lines of a delivery status report from the start of
// b, which is not a field, to the next blank line as a paragraph; b begins
// at offset at of the report.
func (r *reader) reportText(m *message, b []byte, at int) {
	m.warn(gofastcore.SeverityInfo, gofastcore.WarnInputRepaired, "a delivery report has lines that are not header fields; they are read as text")
	raw := bytes.TrimRight(b[:groupEnd(b)], " \t\r\n")
	d, _ := rfc822.DecodeCharsetDefault("", m.def, raw)
	t := gofastcore.ExpandLigatures(strings.TrimSpace(m.text(d)))
	if t == "" || !r.take(m, gofastcore.BlockCost+len(t)) {
		return
	}
	p := gofastcore.Block{Kind: gofastcore.KindParagraph, Text: t}
	m.locate(&p, at, at+len(raw))
	m.part.Blocks = append(m.part.Blocks, p)
}
