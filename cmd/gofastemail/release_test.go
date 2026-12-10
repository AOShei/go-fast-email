package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"
)

// liveHeap collects garbage and returns the heap that is still in use:
// what is reachable, whenever garbage happens to be collected, so that a
// bound on it is not flaky.
func liveHeap() uint64 {
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// firstWrite records the heap in use when the output is first written
// to, and the largest write.
type firstWrite struct {
	live    uint64
	largest int
	total   int
}

func (f *firstWrite) Write(p []byte) (int, error) {
	if f.total == 0 {
		f.live = liveHeap()
	}
	f.total += len(p)
	f.largest = max(f.largest, len(p))
	return len(p), nil
}

// TestJSONWrittenInPieces: the command writes a document's JSON a part
// at a time, never the whole of it beside the document. A message of
// 32 MiB of text gives about as much JSON: when it is first written, the
// heap holds the document, and not its JSON besides, and no write passes
// on more than a part's worth. Before, the JSON was made whole, and
// written at once.
func TestJSONWrittenInPieces(t *testing.T) {
	const n = 32 << 20
	// Paragraphs of 64 KiB, so that the blocks cost little besides their
	// text.
	para := strings.Repeat(strings.Repeat("word ", 15)+"words\n", 64<<10/96)
	path := filepath.Join(t.TempDir(), "big.eml")
	if err := os.WriteFile(path, []byte("From: a@example.org\nSubject: s\n\n"+strings.Repeat(para+"\n", n/len(para))), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-format", "json"}, {"-format", "json", "-children=separate"}} {
		out := &firstWrite{}
		base := liveHeap()
		if code := run(context.Background(), append(args, path), out, io.Discard); code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
		held := out.live - min(out.live, base)
		t.Logf("%v: %.1f MiB of JSON, %.1f MiB held when it is first written, largest write %d KiB",
			args, float64(out.total)/(1<<20), float64(held)/(1<<20), out.largest>>10)
		// The document is about n bytes; its JSON as much again.
		if held > n+8<<20 {
			t.Errorf("%v: %.1f MiB held when the JSON is first written: the JSON (%.1f MiB) is held whole beside the document",
				args, float64(held)/(1<<20), float64(out.total)/(1<<20))
		}
		if out.largest > 1<<20 {
			t.Errorf("%v: a write of %d KiB: the JSON is not written a part at a time", args, out.largest>>10)
		}
	}
}
