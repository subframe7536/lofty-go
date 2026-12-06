package iff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust `AiffParseError::missing_comm`, surfaced as an AIFF FileParseError.
func TestAiffMissingCommError(t *testing.T) {
	var b []byte
	b = append(b, "FORM"...)
	b = binary.BigEndian.AppendUint32(b, 4+8+4)
	b = append(b, "AIFF"...)
	b = append(b, "SSND"...)
	b = binary.BigEndian.AppendUint32(b, 4)
	b = append(b, 0, 0, 0, 0)

	_, err := AiffFileReadFrom(bytes.NewReader(b), meta.NewParseOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || fpe.FileType != meta.FileTypeAiff {
		t.Fatalf("error = %v, want an AIFF FileParseError", err)
	}
	var ipe *IffParseError
	if !errors.As(err, &ipe) || ipe.Message != `file does not contain an "COMM" chunk` {
		t.Fatalf("error = %v, want the Rust missing_comm message", err)
	}
}

// A COMT failure maps through TagParseError (Rust `map_err(TagParseError::from)`).
func TestAiffComtErrorIsTagParseError(t *testing.T) {
	var b []byte
	b = append(b, "FORM"...)
	b = binary.BigEndian.AppendUint32(b, 4+8+12)
	b = append(b, "AIFF"...)
	b = append(b, "COMT"...)
	b = binary.BigEndian.AppendUint32(b, 12)
	b = binary.BigEndian.AppendUint16(b, 1) // one comment
	b = append(b, 0, 0, 0, 0, 0, 0)         // timestamp + marker
	b = binary.BigEndian.AppendUint16(b, 2) // text size
	b = append(b, 0xFF, 0xFE)               // invalid UTF-8

	po := meta.NewParseOptions()
	po.ReadProperties = false
	_, err := AiffFileReadFrom(bytes.NewReader(b), po)
	var tpe *meta.TagParseError
	if !errors.As(err, &tpe) || tpe.TagType != meta.TagTypeAiffText {
		t.Fatalf("error = %v, want an AiffText TagParseError", err)
	}
}

// Rust `AiffTextChunks::remove_comment` only clears the annotations.
func TestAiffRemoveCommentKeepsComt(t *testing.T) {
	tag := &AiffTextTag{Annotations: []string{"anno"}, Comments: []AiffComment{{Text: "comt"}}}
	tag.RemoveComment()
	if len(tag.Annotations) != 0 || len(tag.Comments) != 1 {
		t.Fatalf("after RemoveComment: annotations=%v comments=%v", tag.Annotations, tag.Comments)
	}
	if c, ok := tag.Comment(); !ok || c != "comt" {
		t.Fatalf("Comment() = %q, %v; want the COMT text", c, ok)
	}
}

// Rust `parse_comt_with_invalid_padding`: non-strict keeps the valid comment
// whose odd-length padding byte is non-zero and drops only subsequent comments.
func TestAiffComtInvalidPaddingKeepsCurrentComment(t *testing.T) {
	var comt []byte
	comt = binary.BigEndian.AppendUint16(comt, 2) // 2 comments
	// Comment 1: odd length 3 ("Foo") followed by invalid non-zero padding 0x42
	comt = append(comt, 0, 0, 0, 0, 0, 0)
	comt = binary.BigEndian.AppendUint16(comt, 3)
	comt = append(comt, "Foo"...)
	comt = append(comt, 0x42) // invalid padding
	// Comment 2: "Bar" (should be skipped in non-strict mode)
	comt = append(comt, 0, 0, 0, 0, 0, 0)
	comt = binary.BigEndian.AppendUint16(comt, 3)
	comt = append(comt, "Bar"...)

	var b []byte
	b = append(b, "FORM"...)
	b = binary.BigEndian.AppendUint32(b, uint32(4+8+len(comt))) // #nosec G115 -- small test fixture
	b = append(b, "AIFF"...)
	b = append(b, "COMT"...)
	b = binary.BigEndian.AppendUint32(b, uint32(len(comt))) // #nosec G115 -- small test fixture
	b = append(b, comt...)

	po := meta.NewParseOptions()
	po.ReadProperties = false
	po.ParsingMode = meta.ParsingModeBestAttempt
	f, err := AiffFileReadFrom(bytes.NewReader(b), po)
	if err != nil {
		t.Fatalf("BestAttempt read failed: %v", err)
	}
	tc, ok := f.TextChunks.Get()
	if !ok || len(tc.Comments) != 1 || tc.Comments[0].Text != "Foo" {
		t.Fatalf("comments = %+v, want [Foo]", tc)
	}

	po.ParsingMode = meta.ParsingModeStrict
	if _, err := AiffFileReadFrom(bytes.NewReader(b), po); err == nil {
		t.Fatal("expected strict mode error on invalid COMT padding")
	}
}
