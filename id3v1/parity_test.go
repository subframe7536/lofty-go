package id3v1

import (
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust's set_track truncates with `as u8`; contains() only maps Year.
func TestId3v1SetTrackTruncatesAndContainsYearOnly(t *testing.T) {
	tag := NewId3v1Tag()
	tag.SetTrack(258)
	if n, ok := tag.Track(); !ok || n != 2 {
		t.Fatalf("Track() = %d, %v; want 2", n, ok)
	}
	tag.Year = meta.Some(uint16(1999))
	if !tag.Contains(meta.ItemKeyYear) || tag.Contains(meta.ItemKeyRecordingDate) {
		t.Fatal("Contains must report Year only")
	}
}

func TestId3v1StrictYearMessage(t *testing.T) {
	var buf [128]byte
	copy(buf[:], "TAG")
	copy(buf[93:], "19x9")
	_, err := Id3v1TagParse(buf, meta.ParsingModeStrict)
	var pe *Id3v1ParseError
	if !errors.As(err, &pe) || pe.Message != "expected 4 digit year field" {
		t.Fatalf("error = %v, want the Rust year message", err)
	}
}
