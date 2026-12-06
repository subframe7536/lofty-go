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
	_, err := parseExtendedTextFrame(bytes.NewReader(data), meta.ParsingModeStrict, FrameFlags{}, id3v2Version4)
	var tde *meta.TextDecodingError
	if !errors.As(err, &tde) || tde.Message != "UTF-16 string has no byte order mark" {
		t.Fatalf("error = %v, want the missing-BOM message", err)
	}
}

// The v2.2 picture format is escaped like Rust's `escape_ascii`.
func TestAttachedPictureV22FormatMessage(t *testing.T) {
	data := []byte{0, 'G', 'I', 0x01, 3, 0}
	_, err := parseAttachedPictureFrame(bytes.NewReader(data), meta.ParsingModeStrict, FrameFlags{}, id3v2Version2)
	var fpe *FrameParseError
	if !errors.As(err, &fpe) || fpe.Message != `unexpected picture format "GI\x01"` {
		t.Fatalf("error = %v, want the escaped format", err)
	}
}

// Rust parses genre indexes with `parse::<usize>` / `parse::<u8>`, which
// reject a '-' sign.
func TestGenreIndexRejectsMinusSign(t *testing.T) {
	if got := parseId3Genre("-0", false); got != "-0" {
		t.Fatalf("parseId3Genre(-0) = %q, want -0", got)
	}
	if got := id3v23GenreValue("-0"); got != "-0" {
		t.Fatalf("id3v23GenreValue(-0) = %q, want -0", got)
	}
}

// ParentalAdvisory is parsed with Rust's `parse::<u8>`, which accepts '+'.
func TestParentalAdvisoryAcceptsPlusSign(t *testing.T) {
	if n, ok := advisoryRatingFromStr("+1"); !ok || n != 1 {
		t.Fatalf("advisoryRatingFromStr(+1) = %d, %v; want 1", n, ok)
	}
	if _, ok := advisoryRatingFromStr("-1"); ok {
		t.Fatal("advisoryRatingFromStr(-1) must fail")
	}
}
