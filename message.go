package gofastemail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/mail"
	"slices"
	"strconv"
	"strings"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/rfc822"
	"github.com/go-fast-docs/go-fast-email/internal/clean"
	"github.com/go-fast-docs/go-fast-email/internal/textbody"
)

// Keys of Block.Attrs this library sets.
const (
	// AttrRole: "headers" on the block of the headers a mail program
	// shows; "signature" on a block of the signature.
	AttrRole = gofastcore.AttrRole
	// AttrChildren: on the headers block, the indexes in
	// Document.Children of the documents that came from this message,
	// comma separated.
	AttrChildren = "children"
)

// Values of Attrs["role"] and of the note type this library uses. They are
// core's values (gofastcore.RoleHeaders, NoteHeaders and so on).
const (
	RoleHeaders   = gofastcore.RoleHeaders
	RoleSignature = gofastcore.RoleSignature // the value of textbody.RoleSignature
	// NoteHeaders: a note block that holds the headers a mail program does
	// not show, one "Name: value" per line (in a mailbox). No display
	// reason: the format declares none.
	NoteHeaders = gofastcore.NoteHeaders
	// NotePreamble and NoteEpilogue: the text of a multipart body before
	// its first part and after its last, which no mail program shows. No
	// display reason: the format declares none.
	NotePreamble = gofastcore.NoteMIMEPreamble
	NoteEpilogue = gofastcore.NoteMIMEEpilogue
)

// maxNameBytes bounds a part name, made from the subject (which is in
// full in the heading). A subject of 90 Chinese characters is 270 bytes:
// the bound is well above what mail holds.
const maxNameBytes = 4096

// shown lists the headers a mail program shows above a message, in the
// order they are written in the headers block. The subject is the heading.
var shown = []struct{ key, label string }{
	{"from", "From"}, {"to", "To"}, {"cc", "Cc"}, {"bcc", "Bcc"}, {"date", "Date"},
}

// reader holds what is shared while one file is read.
type reader struct {
	e    *Extractor
	ctx  context.Context
	opts *gofastcore.Options
	text *gofastcore.TextBudget
	dec  *gofastcore.DecodeBudget
	doc  *gofastcore.Document
	// cids are the image IDs given from a Content-ID ("cid:..."), with
	// the hash of their bytes: equal IDs mean equal bytes in a document
	// (core's README), and in a mailbox two messages may give one
	// Content-ID to different pictures.
	cids map[string][sha256.Size]byte
	// owned says the TNEF stream this reader reads (tnefDocument) is a
	// buffer of its own that nothing writes into again, so that the
	// attachments it holds are handed over as owned bytes (see child).
	owned bool
}

// message is the state of one message while it is read.
type message struct {
	// part is the message's part. Its blocks are the heading and the
	// headers, then the body's blocks as they are read.
	part gofastcore.Part
	// Where the message's bytes stand in the file, for Loc.Offset: base
	// is the offset of its first byte; shifts are the offsets, in the
	// bytes read, of the lines a mailbox's ">From " quoting was undone in
	// (each a byte further in the file); placed is false for a message
	// whose bytes are not those of a file (an Outlook message's).
	base   int64
	shifts []int
	placed bool
	// envelopeAt and envelopeEnd are where a mailbox message's "From "
	// line begins and ends (its line break left out) in the file, before
	// its bytes.
	envelopeAt, envelopeEnd int64
	// body is the body of the part being read, as written, for the
	// offsets of the blocks made of it (plainText).
	body bodySource
	// origin, when originSet, is where the next embedded document stands
	// (an Outlook attachment's storage); imageAt is the index plus one of
	// the picture block made for it, 0 for none (placeChild).
	origin    gofastcore.Location
	originSet bool
	imageAt   int
	cut       bool // the text budget is spent
	undecode  bool // the decode budget is spent
	parts     int  // MIME parts seen
	children  []int
	attached  []string
	warned    map[string]bool
	groups    map[string]*group
	slots     []*slot                // one warning per code other than limit.exceeded
	counts    []*group               // the warnCount groups
	head      map[string]rfc822.Cuts // see headCuts
	props     int                    // property readers made, in an Outlook message or TNEF stream
	inline    bool                   // a single message: its headers go to the metadata
	controls  int                    // control characters removed from its text
	def       string                 // Extractor.Charset: the set of text that declares none
	what      string                 // what the part is, for messages: "" (a message), "calendar", "contact list"
	id        string                 // the Message-ID, the anchor of the message's blocks
	rels      []*related             // the multipart/related bodies being read, outermost first
	sibling   *related               // set for the entity read next: the related body it is a resource of
	unlisted  bool                   // the part being read is one its HTML refers to by cid:: not an attachment
}

// related is a multipart/related body being read (RFC 2387): its root,
// an HTML page, refers to the other parts by "cid:" and their Content-ID.
type related struct {
	root bool     // the root is being read
	html [][]byte // the HTML the root holds, decoded
}

// refers reports whether the root's HTML refers to the Content-ID id by
// a "cid:" address (RFC 2392; "cid:" in any case).
func (rel *related) refers(id string) bool {
	if id == "" {
		return false
	}
	for _, h := range rel.html {
		for from := 0; ; {
			i := bytes.Index(h[from:], []byte(id))
			if i < 0 {
				break
			}
			at := from + i
			if at >= 4 && bytes.EqualFold(h[at-4:at], []byte("cid:")) {
				return true
			}
			from = at + 1
		}
	}
	return false
}

// contentID returns the identifier a Content-ID header gives, without its
// angle brackets, as go-fast-html's MHTML reads it.
func contentID(h rfc822.Header) string {
	v, ok := h.Get("Content-ID")
	if !ok {
		return ""
	}
	return strings.Trim(clean.Line(rfc822.DecodeRaw(v, nil)), "<> \t")
}

// decoding is how the message's header text is decoded.
func (m *message) decoding() *rfc822.Decoding {
	return &rfc822.Decoding{Default: m.def, Report: m.charsetReport()}
}

// text is clean.Text for text that is output: it counts the control
// characters removed.
func (m *message) text(s string) string {
	t, n := clean.TextN(s)
	m.controls += n
	return t
}

// line is clean.Line for text that is output (a header value, a
// subject, a name): it counts the control characters removed.
func (m *message) line(s string) string {
	t, n := clean.LineN(s)
	m.controls += n
	return t
}

// warn raises a warning. limit.exceeded is raised once for each message
// (each bound reached cuts something different); any other code is
// raised once per part, the same message given once (see slot).
func (m *message) warn(sev gofastcore.Severity, code, msg string) {
	if code != gofastcore.WarnLimitExceeded {
		g, ok := m.group(code + "\x00\x00" + msg)
		if !ok {
			g.code, g.first, g.sev = code, msg, sev
			m.add(g)
		}
		return
	}
	key := code + "\x00" + msg
	if m.warned[key] {
		return
	}
	if m.warned == nil {
		m.warned = map[string]bool{}
	}
	m.warned[key] = true
	m.part.Warn(sev, code, msg)
}

// The bounds of a warning that stands for many values.
const (
	maxListed = 8      // values named in its message
	maxSeen   = 10_000 // distinct values counted
)

// group is what one kind of event of a part gives: a fixed message (warn),
// the distinct values of one kind (character sets not decoded, transfer
// encodings not known, ...; warnEach), the references of one kind
// (warnRef), or the items one bound cut (warnCount). Its message is set
// to cover every occurrence when the part is finished.
type group struct {
	at    int // warnCount: index of its warning in part.Warnings, if it was kept
	code  string
	sev   gofastcore.Severity
	first string // the message it was written with
	n     int    // distinct values, or items counted
	over  bool
	vals  []string // the first maxListed values, as they are named
	seen  map[string]struct{}
	raw   bool // the values are written as they are, joined by "; "
	many  func(count, list string) string
	count func(n int) string
	// For input.external_reference (warnRef): what several are, the
	// values named, and whether there are more values than are named.
	refs     string
	refVals  []string
	unlisted bool
}

// slot is the one warning of a code other than limit.exceeded in a part,
// as core's README asks of a shared code: it is written when the first
// group of the code occurs, in the order of the part's warnings, and when
// the part is finished its message names each group (numbered, where
// there are several) and its severity is the highest of theirs.
type slot struct {
	at     int // index of its warning in part.Warnings, if it was kept
	code   string
	first  string
	groups []*group
}

// add gives a new group of a code other than limit.exceeded its slot,
// writing the slot's warning if it is the first.
func (m *message) add(g *group) {
	for _, s := range m.slots {
		if s.code == g.code {
			s.groups = append(s.groups, g)
			return
		}
	}
	m.slots = append(m.slots, &slot{at: len(m.part.Warnings), code: g.code, first: g.first, groups: []*group{g}})
	m.part.Warn(g.sev, g.code, g.first)
}

// list names the values: the first maxListed, then how many more.
func (g *group) list() string {
	var b strings.Builder
	for i, v := range g.vals {
		switch {
		case i > 0 && g.raw:
			b.WriteString("; ")
		case i > 0:
			b.WriteString(", ")
		}
		if g.raw {
			b.WriteString(v)
		} else {
			b.WriteString(strconv.Quote(v))
		}
	}
	switch {
	case g.over:
		b.WriteString(" and others")
	case g.n > len(g.vals):
		fmt.Fprintf(&b, " and %d more", g.n-len(g.vals))
	}
	return b.String()
}

// message is the group's message once every occurrence is counted.
func (g *group) message() string {
	switch {
	case g.refs != "" && g.n > 1:
		names := strings.Join(g.vals, "; ")
		if g.unlisted {
			names += " and others"
		}
		return gofastcore.ExternalReferenceMessage(g.n, g.refs+": "+names)
	case g.refs != "":
	case g.count != nil:
		return g.count(g.n)
	case g.many != nil && (g.n > 1 || g.over):
		count := strconv.Itoa(g.n)
		if g.over {
			count = fmt.Sprintf("more than %d", maxSeen)
		}
		return g.many(count, g.list())
	}
	return g.first
}

func (m *message) group(key string) (*group, bool) {
	g, ok := m.groups[key]
	if !ok {
		if m.groups == nil {
			m.groups = map[string]*group{}
		}
		g = &group{at: len(m.part.Warnings)}
		m.groups[key] = g
	}
	return g, ok
}

// warnEach warns once per part of a kind of warning that can be given
// for many distinct values (a character set, a transfer encoding, a
// media type). The first value gives the warning, with the message one;
// if more distinct values follow, its message is many(count, list) once
// the part is finished, the list naming each value as named gives it.
// raw: the names are written as they are, not quoted.
func (m *message) warnEach(sev gofastcore.Severity, code, key, value, named, one string, raw bool, many func(count, list string) string) {
	g, ok := m.group(code + "\x00" + key)
	if !ok {
		g.seen, g.raw, g.many = map[string]struct{}{value: {}}, raw, many
		g.n, g.vals = 1, []string{named}
		g.code, g.first, g.sev = code, one, sev
		m.add(g)
		return
	}
	if _, dup := g.seen[value]; dup || g.over {
		return
	}
	if len(g.seen) >= maxSeen {
		g.over = true
		return
	}
	g.seen[value] = struct{}{}
	g.n++
	if len(g.vals) < maxListed {
		g.vals = append(g.vals, named)
	}
}

// warnRef reports a reference to content outside the message, worded by
// core's ExternalReferenceMessage as in every go-fast library. Each
// reference is a place and counts, the same value given twice counting
// twice (core's README); the first maxListed distinct values are named.
// One names it (one, "an attachment's path: ..."); several are counted
// and named after what they are (many, "attachments' paths"). key is
// the kind: each format has one.
func (m *message) warnRef(key, value, named, one, many string) {
	g, ok := m.group(gofastcore.WarnInputExternalReference + "\x00" + key)
	if !ok {
		g.n, g.raw, g.refs = 1, true, many
		g.vals, g.refVals = []string{named}, []string{value}
		g.code, g.first, g.sev = gofastcore.WarnInputExternalReference, gofastcore.ExternalReferenceMessage(1, one), gofastcore.SeverityWarning
		m.add(g)
		return
	}
	g.n++
	switch {
	case slices.Contains(g.refVals, value):
	case len(g.vals) < maxListed:
		g.vals, g.refVals = append(g.vals, named), append(g.refVals, value)
	default:
		g.unlisted = true
	}
}

// warnCount warns once per part that a bound cut n items; the message is
// text(total) once the part is finished.
func (m *message) warnCount(code, key string, n int, text func(total int) string) {
	g, ok := m.group(code + "\x00" + key)
	g.n += n
	if !ok {
		g.count, g.code, g.first = text, code, text(g.n)
		m.counts = append(m.counts, g)
		m.part.Warn(gofastcore.SeverityError, code, g.first)
	}
}

// finish sets the messages of the grouped warnings and finishes the part.
// A warning is rewritten only where it is still at its place: a part may
// keep only so many warnings, and then it was never written.
func (m *message) finish() {
	if m.controls > 0 {
		msg := strconv.Itoa(m.controls) + " control characters with no meaning as text were removed from the message"
		if m.controls == 1 {
			msg = "1 control character with no meaning as text was removed from the message"
		}
		m.warn(gofastcore.SeverityInfo, gofastcore.WarnTextControlCharactersRemoved, msg)
		m.controls = 0
	}
	ws := m.part.Warnings
	kept := func(at int, code, first string) bool {
		return at < len(ws) && ws[at].Code == code && ws[at].Message == first
	}
	for _, g := range m.counts {
		if kept(g.at, g.code, g.first) {
			ws[g.at].Message = g.message()
		}
	}
	for _, s := range m.slots {
		if !kept(s.at, s.code, s.first) {
			continue
		}
		if len(s.groups) == 1 {
			ws[s.at].Message = s.groups[0].message()
			continue
		}
		// Several kinds of one code: one message naming each.
		var b strings.Builder
		sev := gofastcore.SeverityInfo
		for i, g := range s.groups {
			if i > 0 {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "(%d) %s", i+1, g.message())
			sev = max(sev, g.sev)
		}
		ws[s.at].Message, ws[s.at].Severity = b.String(), sev
	}
	m.slots, m.counts, m.groups = nil, nil, nil
	m.part.Finish()
}

// things writes a count of a noun: "1 word", "2 words", "3 entries".
func things(n int, noun string) string {
	switch {
	case n == 1:
		return "1 " + noun
	case strings.HasSuffix(noun, "y"):
		return strconv.Itoa(n) + " " + noun[:len(noun)-1] + "ies"
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (m *message) charsetReport() rfc822.CharsetFunc {
	return func(label string, res rfc822.CharsetResult) {
		if res.Detected != "" {
			m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnTextEncodingDetected, "detected", res.Detected, res.Detected,
				fmt.Sprintf("text that declares no character set and is not UTF-8 was read as %s, recognised from its bytes; if that is wrong, give the set with Extractor.Charset (command: -charset)", res.Detected), false,
				func(count, list string) string {
					return fmt.Sprintf("text that declares no character set and is not UTF-8 was read in %s sets recognised from its bytes (%s); if that is wrong, give the set with Extractor.Charset (command: -charset)", count, list)
				})
			if res.Replaced {
				m.warn(gofastcore.SeverityWarning, gofastcore.WarnTextUnmappedGlyphs, "bytes not valid in text recognised as "+res.Detected)
			}
			return
		}
		switch {
		case res.Undetermined:
			m.warn(gofastcore.SeverityWarning, gofastcore.WarnTextUnmappedGlyphs,
				"bytes outside ASCII in text that declares no character set are U+FFFD: the text is not UTF-8 and no character set is certain from its bytes; give the set with Extractor.Charset (command: -charset)")
		case label == "" && res.Replaced:
			m.warn(gofastcore.SeverityWarning, gofastcore.WarnTextUnmappedGlyphs, "bytes that are not UTF-8 in text that declares no character set")
		case !res.Known && res.Replaced:
			// All-ASCII text in such a set loses nothing: no warning.
			named := clean.Cut(clean.Line(label), 64)
			m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnTextUnmappedGlyphs, "unknown", label, named,
				fmt.Sprintf("character set %q is not decoded; bytes outside ASCII are U+FFFD", named), false,
				func(count, list string) string {
					return fmt.Sprintf("%s character sets are not decoded (%s); bytes outside ASCII in them are U+FFFD", count, list)
				})
		case res.Replaced:
			named := clean.Cut(clean.Line(label), 64)
			m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnTextUnmappedGlyphs, "invalid", label, named,
				fmt.Sprintf("bytes not valid in character set %q", named), false,
				func(count, list string) string {
					return fmt.Sprintf("bytes not valid in %s character sets (%s)", count, list)
				})
		}
	}
}

// cuts warns of what a bound of the MIME reader left unread or
// undecoded, once per part and bound, with the count.
func (m *message) cuts(c rfc822.Cuts) {
	if c.LongWords > 0 {
		m.warnCount(gofastcore.WarnLimitExceeded, "long words", c.LongWords, func(n int) string {
			return fmt.Sprintf("encoded words that do not end within %d bytes are left as written, not decoded (%s)", rfc822.MaxWord, things(n, "word"))
		})
	}
	if c.LongLabels > 0 {
		m.warnCount(gofastcore.WarnLimitExceeded, "long labels", c.LongLabels, func(n int) string {
			return fmt.Sprintf("encoded words whose character set name is longer than %d bytes are left as written, not decoded (%s)", rfc822.MaxLabel, things(n, "word"))
		})
	}
	if c.Pieces > 0 {
		m.warnCount(gofastcore.WarnLimitExceeded, "pieces", c.Pieces, func(n int) string {
			return fmt.Sprintf("RFC 2231 parameter pieces numbered above %d are not read (%s)", rfc822.MaxPiece, things(n, "piece"))
		})
	}
}

// headCuts returns the cuts to count for a header whose parameters are
// read. In the message's own header (depth 0) it was decoded as a field
// too, where words outside the parameters read are seen, and the
// parameters where pieces are: each bound counts the more it found of the
// two, so that a word is counted once.
func (m *message) headCuts(depth int, key string, c rfc822.Cuts) rfc822.Cuts {
	if depth > 0 {
		return c
	}
	h := m.head[key]
	return rfc822.Cuts{
		LongWords:  max(c.LongWords, h.LongWords),
		LongLabels: max(c.LongLabels, h.LongLabels),
		Pieces:     max(c.Pieces, h.Pieces),
	}
}

// maxFileNameBytes bounds an attachment's file name.
const maxFileNameBytes = 4096

// maxImageText bounds the description of an image.
const maxImageText = 4096

// maxReference bounds a URL or path of content outside the message, as a
// warning names it. The text of a warning is not output: the cut is noted
// in the warning itself, not reported as a limit.
const maxReference = 4096

// reference returns a URL or path of content outside the message quoted,
// cut to maxReference bytes with a note of the cut.
func (m *message) reference(s string) string {
	if len(s) <= maxReference {
		return strconv.Quote(s)
	}
	return fmt.Sprintf("%q (cut at %d of its %d bytes)", clean.Cut(s, maxReference), maxReference, len(s))
}

// fileName returns an attachment's file name as one line, cut in the
// middle where it is longer than maxFileNameBytes so that its extension
// is kept; a cut is reported.
func (m *message) fileName(s string) string {
	s = clean.Line(s)
	if len(s) <= maxFileNameBytes {
		return s
	}
	m.warnCount(gofastcore.WarnLimitExceeded, "file names", 1, func(n int) string {
		return fmt.Sprintf("attachment file names longer than %d bytes are cut to %d by leaving out the middle and keeping the extension (%s)", maxFileNameBytes, maxFileNameBytes, things(n, "name"))
	})
	ext := ""
	if i := strings.LastIndexByte(s, '.'); i >= 0 && len(s)-i <= 255 {
		ext = s[i:]
	}
	const mark = "\u2026" // HORIZONTAL ELLIPSIS
	return clean.Cut(s, maxFileNameBytes-len(ext)-len(mark)) + mark + ext
}

// take takes n bytes from the text budget, and warns once when it is
// spent, in core's words (TextLimitMessage).
func (r *reader) take(m *message, n int) bool {
	if m.cut {
		return false
	}
	if !r.text.Take(n) {
		m.cut = true
		what := m.what
		if what == "" {
			what = "message"
		}
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded,
			gofastcore.TextLimitMessage("the "+what+" is cut off there; embedded documents from there on are listed, not read"))
		return false
	}
	return true
}

// eml reads a file of one message.
func (r *reader) eml(src io.ReaderAt, size int64) (*gofastcore.Document, error) {
	if !r.opts.Parts.Contains(1) {
		return nil, fmt.Errorf("gofastemail: %w", gofastcore.ErrNoPartsSelected)
	}
	limit := r.e.maxMessage()
	n := min(size, limit)
	raw, ok := inPlace(src, size)
	if ok {
		// A message embedded in another one this library reads: its
		// bytes are read where they are, not copied once a level.
		raw = raw[:n]
	} else {
		raw = getBuffer(n)
		if pooled(n) {
			defer putBuffer(raw)
		}
		if got, err := src.ReadAt(raw, 0); int64(got) < n {
			return nil, fmt.Errorf("gofastemail: reading: %v: %w", err, gofastcore.ErrMalformed)
		}
	}
	trimmed := bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	bom := int64(len(raw) - len(trimmed))
	raw = trimmed
	// The header is read once: for whether this is a message at all, and
	// for the message. It is read until the message is.
	s := getScratch()
	defer putScratch(s)
	h, bodyAt, prob := s.ParseHeader(raw, r.e.maxHeader())
	looks := len(h) > 0 && s.First() < lookLimit
	if len(h) == 0 && r.e.maxHeader() < lookLimit {
		// The limit on the header is below the look's: the look may
		// find a field this reading did not reach.
		looks = looksLikeMessage(raw)
	}
	if !looks {
		return nil, fmt.Errorf("gofastemail: not an email message: %w", gofastcore.ErrMalformed)
	}
	r.doc = gofastcore.New("eml")
	r.doc.Source = gofastcore.Source{Format: "eml", Name: r.opts.Name, MIME: "message/rfc822", Size: size}
	m := &message{inline: true, def: r.e.Charset, base: bom, placed: true}
	if size > n {
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("message of %d bytes read to %d", size, n))
	}
	r.readMessage(m, raw, 1, "", h, bodyAt, prob)
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	r.doc.Parts = append(r.doc.Parts, m.part)
	return r.finish(), nil
}

// finish sets what is set once the parts are read.
func (r *reader) finish() *gofastcore.Document {
	return r.doc
}

// lookLimit is how far into a file looksLikeMessage looks for a header
// field.
const lookLimit = 64 << 10

// looksLikeMessage reports whether b begins with a header field.
func looksLikeMessage(b []byte) bool {
	s := getScratch()
	defer putScratch(s)
	h, _, _ := s.ParseHeader(b, lookLimit)
	return len(h) > 0
}

// message reads one message into m.part. envelope is the "From " line of
// a mailbox, without "From ".
func (r *reader) message(m *message, raw []byte, number int, envelope string) {
	// The header is read until the message is: its values are made into
	// strings where they are kept.
	s := getScratch()
	defer putScratch(s)
	h, bodyAt, prob := s.ParseHeader(raw, r.e.maxHeader())
	r.readMessage(m, raw, number, envelope, h, bodyAt, prob)
}

// readMessage reads one message, whose header has been read, into m.part.
func (r *reader) readMessage(m *message, raw []byte, number int, envelope string, h rfc822.Header, bodyAt int, prob rfc822.Problems) {
	m.part.Kind, m.part.Number = gofastcore.PartMessage, number
	r.headerProblems(m, prob)
	report := m.decoding()

	// The header fields as text, in order.
	fields := make([]headerText, 0, len(h))
	for _, f := range h {
		d, c := rfc822.DecodeText(f.Value, report)
		key := lowerKey(f.Name)
		if _, held := m.head[key]; !held && (key == "content-type" || key == "content-disposition") {
			// The one whose parameters are read: counted there, with what
			// reading the parameters finds (see entity).
			if m.head == nil {
				m.head = map[string]rfc822.Cuts{}
			}
			m.head[key] = c
		} else {
			m.cuts(c)
		}
		v := m.line(d)
		fields = append(fields, headerText{key, clean.Line(f.Name), v})
	}
	get := func(key string) []string {
		var out []string
		for _, f := range fields {
			if f.key == key && f.value != "" {
				out = append(out, f.value)
			}
		}
		return out
	}
	subject := strings.Join(get("subject"), " ")
	for _, f := range fields {
		if f.key == "message-id" && f.value != "" {
			m.id = messageID(f.value)
			break
		}
	}
	var lines []string
	for _, s := range shown {
		for _, v := range get(s.key) {
			lines = append(lines, s.label+": "+v)
		}
	}
	before := len(m.part.Blocks)
	headersAt := r.head(m, subject, lines)
	if m.placed {
		// The heading and the headers block stand where their fields do.
		if subject != "" && len(m.part.Blocks) > before && m.part.Blocks[before].Kind == gofastcore.KindHeading {
			if s, e, ok := fieldSpan(h, fields, func(k string) bool { return k == "subject" }); ok {
				m.locate(&m.part.Blocks[before], s, e)
			}
		}
		if headersAt >= 0 {
			if s, e, ok := fieldSpan(h, fields, func(k string) bool { return k != "subject" && isShown(k) }); ok {
				m.locate(&m.part.Blocks[headersAt], s, e)
			}
		}
	}

	if m.inline {
		md := &r.doc.Metadata
		md.Title = gofastcore.ExpandLigatures(subject)
		if from := get("from"); len(from) > 0 {
			md.Authors = []string{gofastcore.ExpandLigatures(from[0])}
		}
		if d := get("date"); len(d) > 0 {
			if t, err := mail.ParseDate(d[0]); err == nil {
				md.Created = t
			}
		}
		md.Extra = joinFields(md.Extra, len(fields), func(yield func(k, v string)) {
			for _, f := range fields {
				yield(f.key, f.value)
			}
		})
	}
	if !m.inline {
		// In a mailbox the metadata is the file's, so the headers that are
		// not shown are a note of the message's part.
		var unshown []headerField
		if envelope != "" {
			unshown = append(unshown, headerField{"From ", "From " + envelope, envelope})
		}
		for _, f := range fields {
			if !isShown(f.key) {
				unshown = append(unshown, headerField{f.name, f.name + ": " + f.value, f.value})
			}
		}
		if r.headersNote(m, unshown) && m.placed {
			// From the "From " line, where there is one, to the last
			// field not shown.
			s, e, ok := fieldSpan(h, fields, func(k string) bool { return !isShown(k) })
			b := &m.part.Blocks[len(m.part.Blocks)-1]
			switch {
			case envelope != "":
				end := m.envelopeEnd
				if ok {
					end = m.fileOffset(e)
				}
				b.Loc.Offset, b.Loc.Length = m.envelopeAt, end-m.envelopeAt
			case ok:
				m.locate(b, s, e)
			}
		}
	}

	r.entity(m, h, raw[bodyAt:], bodyAt, 0, false, "text/plain")
	r.tail(m, headersAt)
}

// headerKeys are the names of the header fields mail most often has, in
// lowercase, by length: lowerKey gives these strings, so that the name of
// such a field is not copied to be lowered (P-11).
var headerKeys = func() (by [32][]string) {
	for _, k := range []string{
		"received", "delivered-to", "date", "from", "subject", "message-id",
		"return-path", "to", "cc", "bcc", "content-type", "mime-version",
		"precedence", "list-unsubscribe", "list-id", "list-help", "list-post",
		"list-subscribe", "list-archive", "list-owner", "authentication-results",
		"reply-to", "content-transfer-encoding", "in-reply-to", "mailing-list",
		"x-original-to", "references", "sender", "x-mailer", "dkim-signature",
		"errors-to", "x-beenthere", "x-mailman-version", "x-virus-scanned",
		"received-spf", "x-spam-level", "x-spam-flag", "x-spam-score",
		"x-spam-status", "x-received", "x-priority", "delivery-date",
		"x-msmail-priority", "user-agent", "x-mimeole", "importance",
		"content-language", "organization", "thread-index", "thread-topic",
		"content-disposition", "content-id", "content-description",
		"accept-language", "arc-seal", "arc-message-signature",
		"arc-authentication-results", "x-originating-ip", "resent-from",
		"resent-to", "resent-date", "resent-message-id",
	} {
		by[len(k)] = append(by[len(k)], k)
	}
	return by
}()

// lowerKey returns a header field's name in lowercase, the key it is
// known by, as strings.ToLower does: without a copy where it is lowercase
// already or one of headerKeys.
func lowerKey(name string) string {
	upper := false
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 0x80 {
			return strings.ToLower(name)
		}
		upper = upper || 'A' <= c && c <= 'Z'
	}
	if !upper {
		return name
	}
	if len(name) < len(headerKeys) {
		for _, k := range headerKeys[len(name)] {
			if strings.EqualFold(k, name) {
				return k
			}
		}
	}
	return strings.ToLower(name)
}

// joinFields adds header values to extra (made if nil and there are any)
// by key, a key given more than once with its values joined by "\n" in
// order. The values of a key are joined once, not one at a time, which
// would copy what is joined so far for each value.
func joinFields(extra map[string]string, n int, fields func(yield func(k, v string))) map[string]string {
	byKey := make(map[string][]string, min(n, 64))
	var order []string
	fields(func(k, v string) {
		if k == "" {
			return
		}
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], v)
	})
	if len(order) > 0 && extra == nil {
		extra = map[string]string{}
	}
	for _, k := range order {
		extra[k] = strings.Join(byKey[k], "\n")
	}
	return extra
}

// headerField is a header a mail program does not show: its name, the
// line as written in a note ("Name: value") and its value.
type headerField struct{ name, line, value string }

// headersNote adds, in a mailbox, the note of the headers a mail program
// does not show (one "Name: value" per line). A header is a header
// whatever it holds: it keeps its provenance in the note's type, and no
// display reason is set (the format declares none).
func (r *reader) headersNote(m *message, fields []headerField) bool {
	lines := make([]string, len(fields))
	for i, f := range fields {
		lines[i] = f.line
	}
	if t := gofastcore.ExpandLigatures(strings.TrimSpace(strings.Join(lines, "\n"))); t != "" && r.take(m, gofastcore.BlockCost+len(t)) {
		m.part.Blocks = append(m.part.Blocks, gofastcore.Block{Kind: gofastcore.KindNote, Text: t,
			Attrs: map[string]string{gofastcore.AttrNoteType: NoteHeaders}})
		return true
	}
	return false
}

// head adds the heading that holds the subject and the block of the
// headers a mail program shows, and returns the index of that block, or
// -1 if there is none.
func (r *reader) head(m *message, subject string, lines []string) int {
	if subject != "" {
		m.part.Name = gofastcore.ExpandLigatures(clean.Cut(subject, maxNameBytes))
		if len(subject) > maxNameBytes {
			m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("the part name, made from a subject of %d bytes, is cut to %d bytes (the heading has the subject in full)", len(subject), maxNameBytes))
		}
		heading := gofastcore.Block{Kind: gofastcore.KindHeading, Level: 1, Text: gofastcore.ExpandLigatures(subject)}
		if r.take(m, gofastcore.BlockCost+len(heading.Text)) {
			m.part.Blocks = append(m.part.Blocks, heading)
		}
	}
	text := gofastcore.ExpandLigatures(strings.Join(lines, "\n"))
	if len(lines) == 0 || !r.take(m, gofastcore.BlockCost+len(text)) {
		return -1
	}
	m.part.Blocks = append(m.part.Blocks, gofastcore.Block{Kind: gofastcore.KindParagraph, Text: text,
		Attrs: map[string]string{AttrRole: RoleHeaders}})
	return len(m.part.Blocks) - 1
}

// tail adds the names of the attachments to the headers block, and
// finishes the part. The body's blocks are in the part already: nothing
// is added to it between the headers and the body.
func (r *reader) tail(m *message, headersAt int) {
	if headersAt >= 0 && (len(m.attached) > 0 || len(m.children) > 0) {
		b := &m.part.Blocks[headersAt]
		if len(m.attached) > 0 {
			extra := "\nAttachments: " + strings.Join(m.attached, ", ")
			if r.take(m, len(extra)) {
				b.Text += extra
			}
		}
		idx := make([]string, len(m.children))
		for i, c := range m.children {
			idx[i] = strconv.Itoa(c)
		}
		b.Attrs[AttrChildren] = strings.Join(idx, ",")
	}
	if len(m.part.Blocks) == 0 {
		m.warn(gofastcore.SeverityInfo, gofastcore.WarnPartNoText, "the message has no text")
	}
	if id := m.anchor(m.id, "Message-ID"); id != "" {
		for i := range m.part.Blocks {
			m.part.Blocks[i].Loc.Anchor = id
		}
	}
	m.finish()
}

// maxAnchor bounds an identifier given as Loc.Anchor on every block it
// names (a Message-ID, a UID). One that long is no identifier a program
// wrote; held on every block, it would multiply the output.
const maxAnchor = 2048

// anchor returns id, the identifier of the message or component as one
// line, for Loc.Anchor; one longer than maxAnchor is not given, and that
// is reported.
func (m *message) anchor(id, what string) string {
	if len(id) <= maxAnchor {
		return id
	}
	m.warnCount(gofastcore.WarnLimitExceeded, "anchors", 1, func(n int) string {
		return fmt.Sprintf("identifiers longer than %d bytes are not given as the anchor (Loc.Anchor) of the blocks they name (%s: %s)", maxAnchor, what, things(n, "identifier"))
	})
	return ""
}

// messageID returns the identifier a Message-ID header gives, without
// its angle brackets ("<a@b>" gives "a@b"); v is one line already.
func messageID(v string) string {
	if i := strings.IndexByte(v, '<'); i >= 0 {
		if j := strings.IndexByte(v[i+1:], '>'); j >= 0 {
			v = v[i+1 : i+1+j]
		}
	}
	return strings.TrimSpace(v)
}

func isShown(key string) bool {
	if key == "subject" {
		return true
	}
	for _, s := range shown {
		if s.key == key {
			return true
		}
	}
	return false
}

func (r *reader) headerProblems(m *message, p rfc822.Problems) {
	r.headerLimits(m, p)
	if p.Malformed {
		m.warn(gofastcore.SeverityInfo, gofastcore.WarnInputRepaired, "a header section ends at a line that is not a header field; the body is taken to begin there")
	}
}

// headerLimits warns where a header section was cut by a bound.
func (r *reader) headerLimits(m *message, p rfc822.Problems) {
	if p.Truncated {
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("a header section is longer than %d bytes; the rest of it is not read", r.e.maxHeader()))
	}
	if p.TooMany {
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("a header section has more than %d fields; the rest are not read", rfc822.MaxFields))
	}
}

// entity reads one MIME entity: its header h and its body, which begins
// at offset at of the message's bytes (-1 when not known). alt is set
// inside an alternative that does not give the message's blocks: there
// every text part is extracted as an embedded document.
func (r *reader) entity(m *message, h rfc822.Header, body []byte, at int, depth int, alt bool, defaultType string) {
	if r.ctx.Err() != nil {
		return
	}
	rel := m.sibling
	m.sibling = nil
	m.parts++
	if m.parts > r.e.maxParts() {
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("the message has more than %d MIME parts; the rest are not read", r.e.maxParts()))
		return
	}
	report := m.decoding()
	mediatype, params := defaultType, map[string]string{}
	if v, ok := h.Get("Content-Type"); ok {
		t, p, c := rfc822.Params(v, report)
		m.cuts(m.headCuts(depth, "content-type", c))
		if strings.Contains(t, "/") {
			mediatype, params = t, p
		} else {
			params = p
		}
	}
	var disposition string
	dparams := map[string]string{}
	if v, ok := h.Get("Content-Disposition"); ok {
		var c rfc822.Cuts
		disposition, dparams, c = rfc822.Params(v, report)
		m.cuts(m.headCuts(depth, "content-disposition", c))
	}
	name := dparams["filename"]
	if name == "" {
		name = params["name"]
	}
	name = m.fileName(name)
	cte := ""
	if v, ok := h.Get("Content-Transfer-Encoding"); ok {
		cte = strings.ToLower(strings.TrimSpace(rfc822.DecodeRaw(v, nil)))
	}
	attachment := disposition == "attachment"

	if strings.HasPrefix(mediatype, "multipart/") {
		if depth >= r.e.maxDepth() {
			m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("multipart bodies nest more than %d deep; the deeper ones are not read", r.e.maxDepth()))
			return
		}
		boundary := params["boundary"]
		if cte == "base64" || cte == "quoted-printable" {
			// Not allowed for a multipart body, and written all the same.
			var ok bool
			if body, ok = r.decode(m, cte, body); !ok {
				return
			}
			at = -1 // the parts are in the decoded body, not the message
		}
		if boundary == "" {
			m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnInputRepaired, "no boundary", mediatype, mediatype, mediatype+" body with no boundary; read as text", false,
				func(count, list string) string {
					return fmt.Sprintf("bodies of %s media types with no boundary (%s); read as text", count, list)
				})
			r.leaf(m, "text/plain", params, name, false, alt, body, false)
			return
		}
		r.multipart(m, mediatype, params, body, at, depth, alt)
		return
	}
	if mediatype == "message/external-body" {
		// The content is somewhere else, named by the parameters. It is
		// passed on as it is and never fetched.
		where := params["url"]
		if where == "" {
			where = params["name"]
			if s := params["site"]; s != "" {
				where = s + ":" + where
			}
		}
		access := clean.Cut(clean.Line(params["access-type"]), 64)
		quoted := m.reference(clean.Line(where))
		m.warnRef("external body", params["access-type"]+"\x00"+where,
			fmt.Sprintf("%s (access type %q)", quoted, access),
			fmt.Sprintf("a part whose content is outside the message, access type %q: %s", access, quoted),
			"parts whose content is outside the message")
	}
	data, _ := r.decode(m, cte, body) // nil when over the limit
	// The body as written, for the places of the blocks made of it.
	m.body = bodySource{ok: body != nil, raw: body, size: len(body), at: at, cte: cte}
	m.imageAt = 0 // a picture block is this part's, or none
	defer func() { m.body = bodySource{at: -1} }()
	cid := contentID(h)
	if rel != nil && !attachment && rel.refers(cid) {
		// A resource of an HTML page the message shows (a picture of an
		// HTML body): extracted, and not named as an attachment.
		m.unlisted = true
		defer func() { m.unlisted = false }()
	}
	if strings.HasPrefix(mediatype, "image/") && !attachment && !alt {
		// A picture a mail program shows in the message: a block at its
		// place, and an embedded document as well.
		var desc string
		if v, ok := h.Get("Content-Description"); ok {
			var c rfc822.Cuts
			desc, c = rfc822.DecodeText(v, report)
			if depth > 0 {
				m.cuts(c) // the message's own header is counted where it is read
			}
		}
		r.image(m, mediatype, name, desc, cid, data)
	}
	// base64 and quoted-printable are decoded into a buffer of the
	// part's own; any other part is a slice of the message, whose
	// buffer goes back to its pool.
	owned := data != nil && (cte == "base64" || cte == "quoted-printable")
	r.leaf(m, mediatype, params, name, attachment, alt, data, owned)
}

// attrAttribute is the key under which a note of type attribute names
// the attribute its text comes from (go-fast-core, NoteAttribute), and
// imageTextName the name MIME gives a picture's description (RFC 2045,
// section 8), written as the RFC writes it however the message does.
const (
	attrAttribute = "attribute"
	imageTextName = "Content-Description"
)

// maxImageRef bounds the "cid:" address used as an image's ID; a longer
// one is replaced by a hash, as go-fast-html's MHTML does.
const maxImageRef = 2048

// image adds an image block for a picture shown in the message: its
// description as text, its file name in Attrs["name"], an ID, its pixel
// size where the format is one the standard library reads, and with
// ImagesData the bytes. The ID is "cid:" and its Content-ID (cid) when it
// has one, the address its HTML body refers to it by, as go-fast-html
// gives the picture in that body and in MHTML; otherwise, or where the
// document gave that ID to other bytes, it is made from the bytes.
//
// With ImagesNone there is no image block, and the picture's description
// (desc, a MIME part's Content-Description: the only text of a picture
// this package reads) is kept as a note where the image block would
// stand, with the same location: type attribute, and the header field's
// name in Attrs["attribute"], as go-fast-core has it for an image's
// alternative text. A picture with no description gives nothing.
func (r *reader) image(m *message, mediatype, name, desc, cid string, data []byte) {
	none := r.opts.Images == gofastcore.ImagesNone
	desc, controls := clean.LineN(desc)
	text := gofastcore.ExpandLigatures(clean.Cut(desc, maxImageText))
	if none && text == "" {
		return
	}
	if !r.take(m, gofastcore.BlockCost+len(text)) {
		return
	}
	if text != "" {
		m.controls += controls
	}
	if len(desc) > maxImageText {
		m.warnCount(gofastcore.WarnLimitExceeded, "image text", 1, func(n int) string {
			return fmt.Sprintf("image descriptions longer than %d bytes are cut to %d (%s)", maxImageText, maxImageText, things(n, "description"))
		})
	}
	if none {
		b := gofastcore.Block{Kind: gofastcore.KindNote, Text: text,
			Attrs: map[string]string{gofastcore.AttrNoteType: gofastcore.NoteAttribute, attrAttribute: imageTextName}}
		if src := m.body; src.ok && src.at >= 0 {
			m.locate(&b, src.at, src.at+src.size)
		}
		m.part.Blocks = append(m.part.Blocks, b)
		return
	}
	img := &gofastcore.Image{MIME: mediatype}
	if len(data) > 0 {
		sum := sha256.Sum256(data)
		img.ID = "sha256-" + hex.EncodeToString(sum[:12])
		if ref := imageRef(cid); ref != "" {
			if prior, ok := r.cids[ref]; !ok || prior == sum {
				if r.cids == nil {
					r.cids = map[string][sha256.Size]byte{}
				}
				r.cids[ref] = sum
				img.ID = ref
			}
		}
		img.Width, img.Height = imageSize(mediatype, data)
		if r.opts.Images == gofastcore.ImagesData {
			// A copy: data may be the bytes of the message, whose buffer
			// is reused once the message is read.
			img.Data = bytes.Clone(data)
		}
	}
	b := gofastcore.Block{Kind: gofastcore.KindImage, Text: text, Image: img}
	if name != "" {
		b.Attrs = map[string]string{gofastcore.AttrName: name}
	}
	if src := m.body; src.ok && src.at >= 0 {
		// The picture's place: its part's body as written.
		m.locate(&b, src.at, src.at+src.size)
	}
	m.part.Blocks = append(m.part.Blocks, b)
	m.imageAt = len(m.part.Blocks) // the embedded document that follows is this picture
}

// imageRef returns the image ID a Content-ID gives: "cid:" and the
// identifier, or "sha256:" and a hash of that where it is longer than
// maxImageRef; "" for none.
func imageRef(cid string) string {
	if cid == "" {
		return ""
	}
	ref := "cid:" + cid
	if len(ref) > maxImageRef {
		sum := sha256.Sum256([]byte(ref))
		ref = "sha256:" + hex.EncodeToString(sum[:16])
	}
	return ref
}

// imageSize returns the pixel size of a PNG, JPEG or GIF image from its
// header, or zeros.
func imageSize(mediatype string, data []byte) (int, int) {
	var decode func(io.Reader) (image.Config, error)
	switch mediatype {
	case "image/png":
		decode = png.DecodeConfig
	case "image/jpeg", "image/jpg", "image/pjpeg":
		decode = jpeg.DecodeConfig
	case "image/gif":
		decode = gif.DecodeConfig
	default:
		return 0, 0
	}
	c, err := decode(bytes.NewReader(data))
	if err != nil || c.Width < 0 || c.Height < 0 {
		return 0, 0
	}
	return c.Width, c.Height
}

// leaf handles a part that is not multipart. data is nil when its content
// could not be decoded within the limits; it is then listed only. owned
// says data is the part's own buffer, which nothing writes into again
// (see child).
func (r *reader) leaf(m *message, mediatype string, params map[string]string, name string, attachment, alt bool, data []byte, owned bool) {
	if mediatype == "text/plain" && !attachment && !alt {
		r.textBody(m, params, data)
		return
	}
	// Only a text body's blocks are placed through the body as written;
	// what any other part gives needs its length alone. Let go of the
	// bytes, so that a part decoded from base64 or quoted-printable and
	// handed on does not hold the message's (see bodySource).
	m.body.raw = nil
	switch {
	case mediatype == "text/html" && !attachment:
		for _, rel := range m.rels {
			if rel.root && data != nil {
				rel.html = append(rel.html, data)
			}
		}
		r.child(m, name, m.withCharset(mediatype, params), data, false, owned)
	case mediatype == "text/plain" && alt:
		r.textChild(m, name, params, data)
	case isTNEF(mediatype) || strings.EqualFold(name, "winmail.dat"):
		r.tnefChild(m, name, mediatype, data, true, owned)
	case isDeliveryStatus(mediatype) || isReturnedHeaders(mediatype):
		// A part of a delivery report: handed on, and named among the
		// attachments, as any message/ or text/ part is.
		if strings.HasPrefix(mediatype, "message/") {
			r.reportChild(m, name, mediatype, mediatype, data, true, owned)
		} else {
			r.reportChild(m, name, mediatype, m.withCharset(mediatype, params), data, attachment || name != "", owned)
		}
	case strings.HasPrefix(mediatype, "message/"):
		r.child(m, name, mediatype, data, true, owned)
	case strings.HasPrefix(mediatype, "text/"):
		r.child(m, name, m.withCharset(mediatype, params), data, attachment || name != "", owned)
	default:
		r.child(m, name, mediatype, data, true, owned)
	}
}

// maxCharsetLabel bounds the character set name passed on in the media
// type of an embedded document. The longest registered name is 45 bytes.
const maxCharsetLabel = 63

// withCharset returns the media type with its charset parameter, which the
// embedded document's extractor needs to read text. A name longer than
// maxCharsetLabel is not passed on, and that is reported.
func (m *message) withCharset(mediatype string, params map[string]string) string {
	cs := rfc822.NormalizeCharset(params["charset"])
	if cs == "" || !rfc822.Token(cs) {
		return mediatype
	}
	if len(cs) > maxCharsetLabel {
		m.warnCount(gofastcore.WarnLimitExceeded, "charset labels", 1, func(n int) string {
			return fmt.Sprintf("character set names longer than %d bytes are not passed on in the media type of an embedded document (%s)", maxCharsetLabel, things(n, "name"))
		})
		return mediatype
	}
	return mediatype + "; charset=" + cs
}

// textBody makes blocks of a text/plain body.
func (r *reader) textBody(m *message, params map[string]string, data []byte) {
	r.plainText(m, params["charset"], flowed(params), data)
}

// flowed returns how the format and delsp parameters say a text/plain
// body is encoded.
func flowed(params map[string]string) textbody.Options {
	return textbody.Options{
		Flowed: strings.EqualFold(params["format"], "flowed"),
		DelSp:  strings.EqualFold(params["delsp"], "yes"),
	}
}

// plainText makes blocks of text in the character set label, encoded as
// o says.
func (r *reader) plainText(m *message, label string, o textbody.Options, data []byte) {
	if data == nil {
		return
	}
	text, res, cmap := rfc822.DecodeCharsetMap(label, m.def, data)
	if !res.Known || res.Replaced || res.Detected != "" {
		if label == "" {
			label = "us-ascii"
		}
		m.charsetReport()(rfc822.NormalizeCharset(label), res)
	}
	if !m.placed || !m.body.ok || m.body.at < 0 {
		text = m.text(text)
		m.part.Blocks, _ = textbody.Blocks(m.part.Blocks, text, o, func(n int) bool { return r.take(m, n) })
		return
	}
	// Each block's place, taken back through the cleaning, the character
	// set and the transfer encoding to the body as written, and so to the
	// file. The body as written is needed only where it was quoted-
	// printable or base64, by the transfer map; otherwise it is let go
	// here, before the blocks are made, so that it is freed while they
	// are, where nothing else holds it (a message's bytes, once the last
	// of its parts is being read; see bodySource).
	at, cte := m.body.at, m.body.cte
	tmap := rfc822.NewTransferMap(cte, m.body.raw)
	var checked []byte // the body as written, for spanCheck only
	if spanCheck != nil {
		checked = m.body.raw
	}
	m.body.raw = nil
	decoded := text
	text = m.text(decoded)
	// The blocks begin and end with lines, which cleaning keeps: their
	// places are found by counting lines where the line breaks are simple,
	// and by stepping through the cleaning otherwise (its map holds a copy
	// of the text, made only then).
	var cstart, cend func(int) int
	if simpleLines(decoded, text) {
		lm := &lineMap{cleaned: text, decoded: decoded}
		cstart, cend = lm.start, lm.end
	} else {
		_, _, kmap := clean.TextMapN(decoded)
		cstart, cend = kmap.Source, kmap.Source
	}
	first := len(m.part.Blocks)
	type span struct{ start, end int }
	var spans []span
	o.Spans = func(start, end int) { spans = append(spans, span{start, end}) }
	m.part.Blocks, _ = textbody.Blocks(m.part.Blocks, text, o, func(n int) bool { return r.take(m, n) })
	for i, sp := range spans {
		start := tmap.Source(cmap.Source(cstart(sp.start)))
		end := tmap.End(cmap.Source(cend(sp.end)))
		m.locate(&m.part.Blocks[first+i], at+start, at+max(end, start))
		if spanCheck != nil {
			spanCheck(checked, cte, label, m.def, res, start, max(end, start), m.part.Blocks[first+i].Text)
		}
	}
}

// spanCheck, set by tests, is called with each body block's place in its
// part's body as written, to check it holds the block's text.
var spanCheck func(raw []byte, cte, label, def string, res rfc822.CharsetResult, start, end int, text string)

// textChild extracts a text/plain part that is not an attachment and does
// not give the message's blocks (an alternative) as an embedded document
// of format txt, read by this library as the message's own text/plain
// body is (paragraphs, quotes, the signature, format=flowed), and not by
// the caller's Child. It goes through ExtractChild all the same, so that
// the depth limit and the budgets apply.
func (r *reader) textChild(m *message, name string, params map[string]string, data []byte) {
	mime := m.withCharset("text/plain", params)
	if data == nil || m.cut {
		r.child(m, name, mime, data, false, false)
		return
	}
	// What the closure needs, not params: a map it held would be on the
	// heap for every part.
	label, enc := params["charset"], flowed(params)
	parent := r.opts.Child
	o := *r.opts
	o.Child = func(ctx context.Context, _, _ string, _ io.ReaderAt, _ int64, co *gofastcore.Options) (*gofastcore.Document, error) {
		co.Child = parent
		return r.e.textDocument(ctx, label, enc, data, co)
	}
	d := o.ExtractChild(r.ctx, name, mime, bytes.NewReader(data), int64(len(data)))
	r.placeChild(m, d)
	m.children = append(m.children, len(r.doc.Children))
	r.doc.Children = append(r.doc.Children, d)
}

// textDocument reads a text/plain part in the character set label,
// encoded as enc says, into a document of one part of kind body.
func (e *Extractor) textDocument(ctx context.Context, label string, enc textbody.Options, data []byte, opts *gofastcore.Options) (*gofastcore.Document, error) {
	ctx, text := gofastcore.WithTextBudget(ctx, opts.Limits)
	defer text.Close()
	ctx, dec := gofastcore.WithDecodeBudget(ctx, opts.Limits, DefaultMaxDecodedBytes)
	defer dec.Close()
	r := &reader{e: e, ctx: ctx, opts: opts, text: text, dec: dec}
	r.doc = gofastcore.New("txt")
	r.doc.Source = gofastcore.Source{Format: "txt", Name: opts.Name, MIME: "text/plain", Size: int64(len(data))}
	m := &message{def: e.Charset, what: "text"}
	m.part.Kind, m.part.Number = gofastcore.PartBody, 1
	r.plainText(m, label, enc, data)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(m.part.Blocks) == 0 {
		m.warn(gofastcore.SeverityInfo, gofastcore.WarnPartNoText, "the text is empty")
	}
	m.finish()
	r.doc.Parts = append(r.doc.Parts, m.part)
	return r.doc, nil
}

// multipart reads a multipart body.
func (r *reader) multipart(m *message, mediatype string, params map[string]string, body []byte, at int, depth int, alt bool) {
	boundary := params["boundary"]
	left := max(r.e.maxParts()-m.parts, 0)
	mp := rfc822.Split(body, boundary, left+1)
	if len(mp.Parts) == 0 {
		m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnInputRepaired, "boundary not found", mediatype, mediatype, mediatype+" body in which the boundary is never found; read as text", false,
			func(count, list string) string {
				return fmt.Sprintf("bodies of %s media types in which the boundary is never found (%s); read as text", count, list)
			})
		r.leaf(m, "text/plain", nil, "", false, alt, body, false)
		return
	}
	if !mp.Closed {
		m.warnEach(gofastcore.SeverityInfo, gofastcore.WarnInputRepaired, "not closed", mediatype, mediatype, mediatype+" body with no closing boundary; the last part runs to its end", false,
			func(count, list string) string {
				return fmt.Sprintf("bodies of %s media types with no closing boundary (%s); the last part of each runs to its end", count, list)
			})
	}
	r.stored(m, NotePreamble, mp.Preamble, at) // the body's start
	// The epilogue's text is made now and its block added after the
	// parts', and each part is let go as it is read: nothing here then
	// holds the body while its last part is read, so that the message's
	// bytes are freed as soon as that part no longer needs them (once
	// decoded from base64 or quoted-printable and handed on, or once a
	// text body is decoded; see bodySource).
	epilogue, epilogueSize := r.storedText(m, mp.Epilogue), len(mp.Epilogue)
	epilogueStart := epilogueAt(at, body, mp.Epilogue)
	more := mp.More
	defaultType := "text/plain"
	if mediatype == "multipart/digest" {
		defaultType = "message/rfc822"
	}
	type sub struct {
		h    rfc822.Header
		body []byte
		at   int // where the body begins in the message's bytes, -1 if not known
	}
	subs := make([]sub, 0, len(mp.Parts))
	for i, p := range mp.Parts {
		h, bodyAt, prob := rfc822.ParseHeader(p, r.e.maxHeader())
		r.headerProblems(m, prob)
		s := sub{h, p[bodyAt:], -1}
		if at >= 0 {
			s.at = at + mp.Offsets[i] + bodyAt
		}
		subs = append(subs, s)
	}
	// next returns part i, which is let go here.
	next := func(i int) sub {
		s := subs[i]
		subs[i] = sub{}
		return s
	}
	if mediatype == "multipart/alternative" && len(subs) > 1 {
		plain := -1
		var kinds []string
		for i, s := range subs {
			t := defaultType
			if v, ok := s.h.Get("Content-Type"); ok {
				if mt, _, _ := rfc822.Params(v, nil); strings.Contains(mt, "/") {
					t = mt
				}
			}
			kinds = append(kinds, t)
			d, _ := s.h.Get("Content-Disposition")
			if dt, _, _ := rfc822.Params(d, nil); t == "text/plain" && dt != "attachment" && plain < 0 {
				plain = i
			}
		}
		if !alt {
			list := clean.Cut(clean.Line(strings.Join(kinds, ", ")), 512)
			one := fmt.Sprintf("%d alternative bodies (%s); the blocks are the text/plain one, the others are embedded documents", len(subs), list)
			if plain < 0 {
				one = fmt.Sprintf("%d alternative bodies (%s), none of them text/plain; each is an embedded document", len(subs), list)
			}
			value := fmt.Sprint(plain >= 0, "\x00", strings.Join(kinds, "\x00"))
			m.warnEach(gofastcore.SeverityWarning, WarnAlternatives, "", value, "("+list+")", one, true,
				func(count, list string) string {
					return fmt.Sprintf("%s sets of alternative bodies of different kinds: %s; in each, a text/plain body that is not an attachment gives the blocks, the others are embedded documents", count, list)
				})
		}
		for i := range subs {
			s := next(i)
			r.entity(m, s.h, s.body, s.at, depth+1, alt || plain >= 0 && i != plain, defaultType)
		}
	} else if mediatype == "multipart/related" {
		// The root is the part the start parameter names, else the
		// first (RFC 2387). The parts after it that its HTML refers to are
		// read as its resources.
		root := 0
		if start := strings.Trim(clean.Line(params["start"]), "<> \t"); start != "" {
			for i, s := range subs {
				if contentID(s.h) == start {
					root = i
					break
				}
			}
		}
		rel := &related{}
		m.rels = append(m.rels, rel)
		for i := range subs {
			if i == root {
				rel.root = true
			} else {
				m.sibling = rel
			}
			s := next(i)
			r.entity(m, s.h, s.body, s.at, depth+1, alt, defaultType)
			rel.root, m.sibling = false, nil
		}
		m.rels = m.rels[:len(m.rels)-1]
	} else {
		for i := range subs {
			s := next(i)
			r.entity(m, s.h, s.body, s.at, depth+1, alt, defaultType)
		}
	}
	if more {
		m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, fmt.Sprintf("the message has more than %d MIME parts; the rest are not read", r.e.maxParts()))
	}
	r.storedBlock(m, NoteEpilogue, epilogue, epilogueStart, epilogueSize)
}

// stored adds the text of a preamble or epilogue as a note whose type
// says where it came from. No display reason is set: the format declares
// none.
func (r *reader) stored(m *message, kind string, raw []byte, at int) {
	r.storedBlock(m, kind, r.storedText(m, raw), at, len(raw))
}

// storedText is the text of a note stored made of raw, "" for none.
func (r *reader) storedText(m *message, raw []byte) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	text, _ := rfc822.DecodeCharsetDefault("", m.def, raw)
	return strings.TrimSpace(m.text(text))
}

// storedBlock adds the note of stored, its text made by storedText of
// size bytes at offset at of the message's bytes (-1 if not known).
func (r *reader) storedBlock(m *message, kind, text string, at, size int) {
	if text == "" {
		return
	}
	if !r.take(m, gofastcore.BlockCost+len(text)) {
		return
	}
	b := gofastcore.Block{Kind: gofastcore.KindNote, Text: text,
		Attrs: map[string]string{gofastcore.AttrNoteType: kind}}
	if at >= 0 {
		m.locate(&b, at, at+size)
	}
	m.part.Blocks = append(m.part.Blocks, b)
}

// decode undoes a transfer encoding, within the decode budget.
func (r *reader) decode(m *message, cte string, body []byte) ([]byte, bool) {
	var out []byte
	switch cte {
	case "base64":
		var bad bool
		if out, bad = rfc822.Base64Checked(body); bad {
			m.warn(gofastcore.SeverityInfo, gofastcore.WarnInputRepaired, "base64 with characters outside its alphabet; they are skipped")
		}
	case "quoted-printable":
		out = rfc822.QuotedPrintable(body)
	case "", "7bit", "8bit", "binary":
		out = body
	default:
		v := clean.Cut(clean.Line(cte), 64)
		// input.repaired, as go-fast-html's MHTML has it (both read MIME
		// with core's rfc822), at warning: the part is read undecoded, so
		// its text may be wrong.
		m.warnEach(gofastcore.SeverityWarning, gofastcore.WarnInputRepaired, "transfer encoding", cte, v,
			fmt.Sprintf("transfer encoding %q is not base64, quoted-printable, 7bit, 8bit or binary; the bytes are taken as they are", v), false,
			func(count, list string) string {
				return fmt.Sprintf("%s transfer encodings that are not base64, quoted-printable, 7bit, 8bit or binary (%s); the bytes are taken as they are", count, list)
			})
		out = body
	}
	if m.undecode || !r.dec.Take(int64(len(out))) {
		if !m.undecode {
			m.undecode = true
			m.warn(gofastcore.SeverityError, gofastcore.WarnLimitExceeded, gofastcore.DecodeLimitMessage("the rest of the message's parts are listed, not read"))
		}
		return nil, false
	}
	return out, true
}

// child hands a part to the extractor of embedded documents. data nil
// lists it without content. owned says data is a buffer made for it
// (decoded, or read out of a compound file) that nothing writes into
// again: it is handed over with gofastcore.OwnedBytes, so that an
// extractor that holds its input in memory (go-fast-pdf) reads it in
// place; a slice of the message, whose buffer goes back to its pool, is
// never owned.
func (r *reader) child(m *message, name, mime string, data []byte, attachment, owned bool) {
	var src io.ReaderAt
	switch {
	case data == nil || m.cut:
	case owned:
		src = gofastcore.OwnedBytes(data)
	default:
		src = newView(data)
	}
	r.hand(m, name, mime, src, int64(len(data)), attachment)
}

// hand hands an embedded document of size bytes to ExtractChild, src nil
// listing it without content, and adds it to the message (see child).
func (r *reader) hand(m *message, name, mime string, src io.ReaderAt, size int64, attachment bool) {
	if r.ctx.Err() != nil {
		return
	}
	r.add(m, r.opts.ExtractChild(r.ctx, name, mime, src, size), name, mime, attachment)
}

// add adds the embedded document d, made of a part named name of media
// type mime, to the message, and names it among the attachments if
// attachment says so.
func (r *reader) add(m *message, d *gofastcore.Document, name, mime string, attachment bool) {
	r.placeChild(m, d)
	m.children = append(m.children, len(r.doc.Children))
	r.doc.Children = append(r.doc.Children, d)
	if attachment && !m.unlisted {
		label := name
		if label == "" {
			label = "(" + mime + ")"
		}
		m.attached = append(m.attached, gofastcore.ExpandLigatures(label))
	}
}

// epilogueAt is where a multipart body's epilogue, the end of the body,
// begins in the message's bytes, the body beginning at at (-1 if not
// known).
func epilogueAt(at int, body, epilogue []byte) int {
	if at < 0 {
		return -1
	}
	return at + len(body) - len(epilogue)
}

// headerText is a header field as text: its name in lowercase (its key),
// as written, and its value decoded, in the order of the header.
type headerText struct{ key, name, value string }

// placeChild says where the embedded document d, about to be added to the
// document's children, stands in the message (Source.Origin): the
// message's part, and where it is in it: an Outlook attachment's storage
// (m.origin), or a MIME part's body as written in the file. The picture
// block made for it, if any, names it (gofastcore.AttrChild).
func (r *reader) placeChild(m *message, d *gofastcore.Document) {
	if d == nil {
		return
	}
	at := strconv.Itoa(len(r.doc.Children) + 1)
	if d.Source.Origin == nil {
		o := &gofastcore.ChildPlace{Part: m.part.Number}
		switch src := m.body; {
		case m.originSet:
			o.Loc = m.origin
		case m.placed && src.ok && src.at >= 0:
			var b gofastcore.Block
			m.locate(&b, src.at, src.at+src.size)
			o.Loc = b.Loc
		}
		d.Source.Origin = o
	}
	if i := m.imageAt - 1; i >= 0 && i < len(m.part.Blocks) && m.part.Blocks[i].Kind == gofastcore.KindImage {
		b := &m.part.Blocks[i]
		if b.Attrs == nil {
			b.Attrs = map[string]string{}
		}
		b.Attrs[gofastcore.AttrChild] = at
	}
	m.imageAt = 0
}
