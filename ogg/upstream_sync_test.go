package ogg

import (
	"bytes"
	"math"
	"os"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/testutil"
)

// Regression test for upstream lofty-rs 63ee24b8 (issue #801):
// Extreme Opus granule positions (huge overflow-inducing values or tiny values
// that round down to 0ms) must never panic.
func TestOpusExtremeGranulePositions(t *testing.T) {
	makeOpus := func(lastGranule uint64) []byte {
		var out []byte
		out = append(out, oggTestPage(0, 0, oggPageBOS, [][]byte{oggTestOpusIdent()})...)
		out = append(out, oggTestPage(1, 0, 0, [][]byte{append([]byte("OpusTags"), oggTestCommentPayload("v")...)})...)
		out = append(out, oggTestPage(2, lastGranule, oggPageEOS, [][]byte{{0xAA}})...)
		return out
	}

	// Huge granule position: 128-bit MulDivRound must not overflow/panic.
	if _, err := OggOpusFileReadFrom(bytes.NewReader(makeOpus(math.MaxUint64-1)), meta.NewParseOptions()); err != nil {
		t.Fatalf("huge granule OggOpusFileReadFrom: %v", err)
	}

	// Tiny granule position (1 sample at 48kHz rounds to 0ms): must not divide by zero.
	f, err := OggOpusFileReadFrom(bytes.NewReader(makeOpus(1)), meta.NewParseOptions())
	if err != nil {
		t.Fatalf("tiny granule OggOpusFileReadFrom: %v", err)
	}
	if f.Properties.Duration != 0 || f.Properties.OverallBitrate != 0 || f.Properties.AudioBitrate != 0 {
		t.Fatalf("tiny granule props = %+v, want zero duration/bitrates", f.Properties)
	}
}

// Regression test for upstream lofty-rs 0dad3329 (issue #803):
// Opus files with a channel count of 0 must return an error instead of panicking.
func TestOpusZeroChannels(t *testing.T) {
	data, err := os.ReadFile(testutil.Path("lofty-rs", "lofty", "tests", "fuzz", "assets", "opusfile_read_from", "crash-54a4e05eb26ff141da8dc9a67b170857ae8aa2a6"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OggOpusFileReadFrom(bytes.NewReader(data), meta.NewParseOptions()); err == nil {
		t.Fatal("expected error for Opus file with 0 channels, got nil")
	}
}
