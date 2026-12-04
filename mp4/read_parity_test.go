package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

func mp4TestAtom(name string, payload []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(8+len(payload)))
	b = append(b, name...)
	return append(b, payload...)
}

var mp4TestFtyp = mp4TestAtom("ftyp", []byte{'M', '4', 'A', ' ', 0, 0, 0, 0})

// Rust: MP4 parse errors carry FileType::Mp4, and an invalid atom ident is
// reported with its escaped bytes in strict mode.
func TestMp4InvalidIdentErrorParity(t *testing.T) {
	data := append(append([]byte(nil), mp4TestFtyp...), mp4TestAtom("mo\x01v", nil)...)

	po := meta.NewParseOptions()
	po.ParsingMode = meta.ParsingModeStrict
	_, err := Mp4FileReadFrom(bytes.NewReader(data), po)
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeMp4 {
		t.Fatalf("error = %v, want an MP4 FileParseError", err)
	}
	// Moov::find swallows atom header errors, so this surfaces as a missing moov.
	var mpe *Mp4ParseError
	if !errors.As(err, &mpe) || mpe.Message != `file does not contain a "moov" atom` {
		t.Fatalf("error = %v, want the missing-moov message", err)
	}

	_, err = mp4ReadBoxBound(bytes.NewReader(mp4TestAtom("mo\x01v", nil)), 8, meta.ParsingModeStrict)
	if !errors.As(err, &mpe) || mpe.Message != `atom ident 'mo\x01v' contains invalid characters` {
		t.Fatalf("error = %v, want the escaped-ident message", err)
	}
}

// Rust maps ilst_from_udta failures through TagParseError.
func TestMp4UdtaErrorIsTagParseError(t *testing.T) {
	// A full meta whose only child declares a size smaller than its header.
	bad := append(binary.BigEndian.AppendUint32(nil, 4), "ilst"...)
	metaAtom := mp4TestAtom("meta", append([]byte{0, 0, 0, 0}, bad...))
	moov := mp4TestAtom("moov", mp4TestAtom("udta", metaAtom))
	data := append(append([]byte(nil), mp4TestFtyp...), moov...)

	po := meta.NewParseOptions()
	po.ReadProperties = false
	_, err := Mp4FileReadFrom(bytes.NewReader(data), po)
	var tpe *meta.TagParseError
	if !errors.As(err, &tpe) || tpe.TagType != meta.TagTypeMp4Ilst {
		t.Fatalf("error = %v, want an Mp4Ilst TagParseError", err)
	}
}

// Rust's write_to maps verify/missing-moov failures through FileParseError
// into the returned FileEncodingError.
func TestMp4WriteParseErrorIsEncodingError(t *testing.T) {
	mem := &memFileLike{buf: append([]byte(nil), mp4TestFtyp...)}
	ilst := NewIlst()
	ilst.SetTitle("t")
	err := mp4WriteIlstDataInner(mem, ilst, meta.NewWriteOptions())
	var fee *meta.FileEncodingError
	if !errors.As(err, &fee) || fee.FileType != meta.FileTypeMp4 {
		t.Fatalf("error = %v, want an MP4 FileEncodingError", err)
	}
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeMp4 {
		t.Fatalf("error = %v, want a wrapped MP4 FileParseError", err)
	}
}
