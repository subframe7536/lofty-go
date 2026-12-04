package lyrics3

import (
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// The 0xFF rejection message uses Rust's write_field context strings.
func TestLyrics3v2InvalidCharacterContext(t *testing.T) {
	tag := NewLyrics3v2Tag()
	tag.ExtendedAlbumName = meta.Some("ÿ")
	wo := meta.NewWriteOptions()
	wo.LossyTextEncoding = false
	_, err := tag.encode(wo)
	var pe *Lyrics3v2ParseError
	if !errors.As(err, &pe) || pe.Message != "album name contains invalid characters" {
		t.Fatalf("error = %v, want the Rust context message", err)
	}
}
