package gofastemail

import (
	"bufio"
	"bytes"
	"io"
	"sync"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-core/rfc822"
)

// Memory used while one message is read, and never after, is reused from
// one message to the next: the message's bytes, the scratch of its header,
// and the reader that finds the messages of a mailbox. Go empties the
// pools as it collects garbage, so what they hold is bounded by what the
// workers use at once.
//
// Nothing in a Document may refer to this memory. Text is made into
// strings, which copy; the bytes of an image are copied (see image); an
// embedded document's extractor is handed a reader, which copies, but for
// this library reading an embedded message (view).

// A view is the reader child hands an embedded document that is a slice
// of a message's bytes, as bytes.NewReader would. Only this library knows
// it: when the embedded document is a message read by this library (eml),
// its bytes are read in place, where a copy would hold the message once
// for every level it is embedded in. That is safe as the bytes outlive the
// reading: they are the embedding message's, which is read until its
// embedded documents are, and nothing in a Document refers to them.
type view struct {
	bytes.Reader
	b []byte
}

func newView(b []byte) *view {
	v := &view{b: b}
	v.Reset(b)
	return v
}

// inPlace returns the bytes behind src when it is a view or a reader of
// gofastcore.OwnedBytes and holds size bytes. They are read, never
// written into, and never given back to a pool.
func inPlace(src io.ReaderAt, size int64) ([]byte, bool) {
	if v, ok := src.(*view); ok && int64(len(v.b)) == size {
		return v.b, true
	}
	return gofastcore.BytesOf(src, size)
}

// Message buffers come in classes of powers of two from 256 bytes to
// 8 MiB; a larger message has a buffer of its own. The classes start
// small so that a buffer the pool cannot give (it is emptied as garbage
// is collected) costs about what is read: a mailbox of a great many tiny
// messages looks at 256 bytes of each one's header.
const (
	minBufferClass = 8  // 256 bytes
	maxBufferClass = 23 // 8 MiB
)

var bufferPools [maxBufferClass + 1]sync.Pool

// poisonReleased, set by tests, overwrites memory as it is given back, so
// that a document that still refers to it shows it at once.
var poisonReleased bool

func poison(b []byte) {
	if poisonReleased {
		for i := range b {
			b[i] = 0xFF
		}
	}
}

func bufferClass(size int64) int {
	c := minBufferClass
	for c <= maxBufferClass && int64(1)<<c < size {
		c++
	}
	return c
}

// getBuffer returns a buffer of size bytes, from a pool when there is one
// of its class (see pooled). What it holds is not cleared.
func getBuffer(size int64) []byte {
	c := bufferClass(size)
	if c > maxBufferClass {
		return make([]byte, size)
	}
	if p, ok := bufferPools[c].Get().(*[]byte); ok {
		return (*p)[:size]
	}
	return make([]byte, size, int64(1)<<c)
}

// pooled reports whether getBuffer takes a buffer of size bytes from a
// pool, to be given back with putBuffer once it is read. A larger one is
// made for its reading alone and never given back: the reader holds it
// only where it reads it (no deferred putBuffer), so that it is freed as
// soon as nothing refers to it, while what was made of it is still being
// made, and not when the reading ends. A message of 100 MiB is then not
// held beside its text.
func pooled(size int64) bool { return bufferClass(size) <= maxBufferClass }

// putBuffer gives back a buffer of getBuffer: nothing may use it after.
func putBuffer(b []byte) {
	c := bufferClass(int64(cap(b)))
	if c > maxBufferClass || int64(cap(b)) != int64(1)<<c {
		return
	}
	b = b[:cap(b)]
	poison(b)
	bufferPools[c].Put(&b)
}

var scratchPool = sync.Pool{New: func() any { return new(rfc822.Scratch) }}

// getScratch returns a scratch for one header, to be given back with
// putScratch once nothing refers to the header.
func getScratch() *rfc822.Scratch { return scratchPool.Get().(*rfc822.Scratch) }

func putScratch(s *rfc822.Scratch) {
	if poisonReleased {
		s.Poison()
	}
	if s.Small() {
		scratchPool.Put(s)
	}
}

// Readers of a mailbox have buffers of 4 KiB to 64 KiB, in powers of two.
const (
	minReaderClass = 12 // 4 KiB
	maxReaderClass = 16 // 64 KiB
)

var readerPools [maxReaderClass + 1]sync.Pool

// getReader returns a reader of r with a buffer of at least size bytes, at
// most 64 KiB.
func getReader(r io.Reader, size int64) *bufio.Reader {
	c := minReaderClass
	for c < maxReaderClass && int64(1)<<c < size {
		c++
	}
	if br, ok := readerPools[c].Get().(*bufio.Reader); ok {
		br.Reset(r)
		return br
	}
	return bufio.NewReaderSize(r, 1<<c)
}

// putReader gives back a reader of getReader: nothing may use it after.
func putReader(br *bufio.Reader) {
	br.Reset(nil)
	for c := minReaderClass; c <= maxReaderClass; c++ {
		if br.Size() == 1<<c {
			readerPools[c].Put(br)
			return
		}
	}
}
