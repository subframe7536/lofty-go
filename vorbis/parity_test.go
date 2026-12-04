package vorbis

import (
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// The strict invalid-key message escapes the raw key bytes like Rust's
// `<[u8]>::escape_ascii` (UTF-8 bytes become \xNN, quotes are escaped).
func TestInvalidKeyMessageEscapesLikeRust(t *testing.T) {
	comment := "é'~=v"
	var b []byte
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint32(b, 1)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(comment)))
	b = append(b, comment...)

	po := meta.NewParseOptions()
	po.ParsingMode = meta.ParsingModeStrict
	_, err := ParseVorbisComments(b, po)
	var pe *VorbisCommentsParseError
	want := `invalid item key: \xc3\xa9\'~`
	if !errors.As(err, &pe) || pe.Message != want {
		t.Fatalf("error = %v, want message %q", err, want)
	}
}
