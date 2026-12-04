package id3v2

import (
	"bytes"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// A UTF-16 TXXX whose description and content both lack a BOM reports
// Rust's `TextDecodingError::utf16_missing_bom`.
func TestExtendedTextFrameMissingBomMessage(t *testing.T) {
	// encoding UTF-16, empty description (terminator only), BOM-less content
	data := []byte{1, 0, 0, 'a', 0}
	_, err := parseExtendedTextFrame(bytes.NewReader(data), FrameFlags{}, id3v2Version4)
	var tde *meta.TextDecodingError
	if !errors.As(err, &tde) || tde.Message != "UTF-16 string has no byte order mark" {
		t.Fatalf("error = %v, want the missing-BOM message", err)
	}
}

// The v2.2 picture format is escaped like Rust's `escape_ascii`.
func TestAttachedPictureV22FormatMessage(t *testing.T) {
	data := []byte{0, 'G', 'I', 0x01, 3, 0}
	_, err := parseAttachedPictureFrame(bytes.NewReader(data), FrameFlags{}, id3v2Version2)
	var fpe *FrameParseError
	if !errors.As(err, &fpe) || fpe.Message != `unexpected picture format "GI\x01"` {
		t.Fatalf("error = %v, want the escaped format", err)
	}
}
