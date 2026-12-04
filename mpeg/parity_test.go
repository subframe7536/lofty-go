package mpeg

import (
	"bytes"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust reports "file contains an invalid frame" (as an MPEG FileParseError)
// when no frame sync is found and properties are requested.
func TestMpegNoFramesError(t *testing.T) {
	data := bytes.Repeat([]byte{0x01}, 64)
	_, err := MpegFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeMpeg {
		t.Fatalf("error = %v, want an MPEG FileParseError", err)
	}
	var mpe *MpegParseError
	if !errors.As(err, &mpe) || mpe.Message != "file contains an invalid frame" {
		t.Fatalf("error = %v, want the Rust invalid-frame message", err)
	}

	po := meta.NewParseOptions()
	po.ReadProperties = false
	if _, err := MpegFileReadFrom(bytes.NewReader(data), po); err != nil {
		t.Fatalf("without properties: %v", err)
	}
}
