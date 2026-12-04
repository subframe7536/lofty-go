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
