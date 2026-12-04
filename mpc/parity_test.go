package mpc

import (
	"bytes"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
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
