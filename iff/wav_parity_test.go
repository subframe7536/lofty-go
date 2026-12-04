package iff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust `From<WavParseError> for FileParseError` always sets FileType::Wav.
func TestWavErrorCarriesFileType(t *testing.T) {
	var b []byte
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, 4)
	b = append(b, "WAVE"...)

	_, err := WavFileReadFrom(bytes.NewReader(b), meta.NewParseOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeWav {
		t.Fatalf("error = %v, want a WAV FileParseError", err)
	}
}

// A strict-mode chunk error inside LIST/INFO maps through TagParseError
// (Rust `parse_riff_info` -> RiffInfoListParseError).
func TestWavRiffInfoChunkErrorIsTagParseError(t *testing.T) {
	var info []byte
	info = append(info, "INFO"...)
	info = append(info, 0x01, 'A', 'R', 'T') // invalid FourCC
	info = binary.LittleEndian.AppendUint32(info, 0)

	var b []byte
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(4+8+len(info)))
	b = append(b, "WAVE"...)
	b = append(b, "LIST"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(info)))
	b = append(b, info...)

	po := meta.NewParseOptions()
	po.ReadProperties = false
	po.ParsingMode = meta.ParsingModeStrict
	_, err := WavFileReadFrom(bytes.NewReader(b), po)
	var tpe *meta.TagParseError
	if !errors.As(err, &tpe) || tpe.TagType != meta.TagTypeRiffInfo {
		t.Fatalf("error = %v, want a RiffInfo TagParseError", err)
	}
}
