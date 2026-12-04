package flac

import (
	"bytes"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust maps a VORBIS_COMMENT parse failure through TagParseError into the
// FLAC FileParseError.
func TestFlacVorbisCommentErrorIsTagParseError(t *testing.T) {
	data := []byte("fLaC")
	data = append(data, 0x00, 0x00, 0x00, 34) // STREAMINFO, not last
	data = append(data, make([]byte, 34)...)
	data = append(data, 0x80|blockIDVorbisComment, 0x00, 0x00, 8) // last
	data = append(data, 100, 0, 0, 0, 0, 0, 0, 0)                 // vendor length overruns the block

	_, err := FlacFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeFlac {
		t.Fatalf("error = %v, want a FLAC FileParseError", err)
	}
	var tpe *meta.TagParseError
	if !errors.As(err, &tpe) || tpe.TagType != meta.TagTypeVorbisComments {
		t.Fatalf("error = %v, want a VorbisComments TagParseError", err)
	}
}
