package mpc

import (
	"bytes"
	"errors"
	"os"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/testutil"
)

// An SV8 stream without a Stream Header packet reports version 0 (Rust's
// default StreamHeader), not 8.
func TestMpcSv8VersionWithoutStreamHeader(t *testing.T) {
	// Trailing zeros: the end-tag scan seeks 32 bytes back from EOF.
	data := append(append([]byte("MPCK"), 'S', 'E', 3), make([]byte, 32)...)
	f, err := MusepackFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.StreamVersion() != MpcStreamVersionSv8 || f.Properties.Version != 0 {
		t.Fatalf("stream version = %v, properties version = %d; want SV8 / 0", f.StreamVersion(), f.Properties.Version)
	}

	strict := meta.NewParseOptions()
	strict.ParsingMode = meta.ParsingModeStrict
	_, err = MusepackFileReadFrom(bytes.NewReader(data), strict)
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeMpc {
		t.Fatalf("strict error = %v, want an MPC FileParseError", err)
	}
}

// Regression test for upstream lofty-rs 21aac827 (issue #810):
// Huge SV8 sample count must not overflow or panic during duration/bitrate calculation.
func TestMpcSv8HugeSampleCount(t *testing.T) {
	data, err := os.ReadFile(testutil.Path("lofty-rs", "lofty", "tests", "fuzz", "assets", "mpcfile_read_from", "crash-a2d5885950c78eacd8a42ab7307186461cef23ef"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = MusepackFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
}
