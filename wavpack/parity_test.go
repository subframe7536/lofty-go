package wavpack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/util"
)

func wvBlock(blockSize uint32) []byte {
	b := append([]byte("wvpk"), make([]byte, 28)...)
	binary.LittleEndian.PutUint32(b[4:], blockSize)
	return append(b, make([]byte, 64)...)
}

// Strict-mode header failures use Rust's parse_wv_header error kinds and the
// error carries FileTypeWavPack.
func TestWavPackStrictHeaderErrorKinds(t *testing.T) {
	strict := meta.NewParseOptions()
	strict.ParsingMode = meta.ParsingModeStrict

	_, err := WavPackFileReadFrom(bytes.NewReader(wvBlock(10)), strict)
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeWavPack {
		t.Fatalf("error = %v, want a WavPack FileParseError", err)
	}
	var ned *util.NotEnoughDataError
	if !errors.As(err, &ned) {
		t.Fatalf("error = %v, want NotEnoughDataError", err)
	}

	_, err = WavPackFileReadFrom(bytes.NewReader(wvBlock(2_000_000)), strict)
	var tmd *meta.TooMuchDataError
	if !errors.As(err, &tmd) {
		t.Fatalf("error = %v, want TooMuchDataError", err)
	}

	junk := bytes.Repeat([]byte{1}, 96)
	_, err = WavPackFileReadFrom(bytes.NewReader(junk), strict)
	if !errors.As(err, &fpe) || !fpe.IsUnknownFormat() {
		t.Fatalf("error = %v, want UnknownFormatError", err)
	}
}
