package gofastemail

import (
	"testing"

	"github.com/go-fast-docs/go-fast-core"
)

// A path in a .msg file's compound file that holds a control character,
// C1 among them, is no place: go-fast-core's Validate allows none in a
// string.
func TestPathControl(t *testing.T) {
	for _, c := range []struct {
		path string
		want bool
	}{
		{"__attach_version1.0_#00000000", true},
		{"Pièce", true},
		{"_\x01", false},
		{"_\x7f", false},
		{"_\u0080", false},
		{"_\u009f", false},
		{"_\xff", false},
	} {
		if got := gofastcore.PathOK(c.path); got != c.want {
			t.Errorf("%q: %v, want %v", c.path, got, c.want)
		}
		if c.want {
			doc := gofastcore.New("doc")
			doc.Parts = []gofastcore.Part{{Kind: gofastcore.PartBody, Number: 1,
				Blocks: []gofastcore.Block{{Kind: gofastcore.KindParagraph, Text: "Text.", Loc: gofastcore.Location{Path: c.path}}}}}
			if err := doc.Validate(); err != nil {
				t.Errorf("%q: %v", c.path, err)
			}
		}
	}
}
