package dsf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust `read_properties` validates fmt fields in on-disk order with
// distinct messages; a bad channel type is reported before a bad count.
func TestDsfFmtValidationOrderAndMessages(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(b []byte)
		want   string
	}{
		{"missing DSD", func(b []byte) { copy(b, "XSD ") }, `file missing "DSD " chunk`},
		{"fmt id", func(b []byte) { copy(b[28:], "fmt\x00") }, `expected fmt chunk, found: fmt\x00`},
		{"fmt size", func(b []byte) { binary.LittleEndian.PutUint64(b[32:], 60) }, "expected fmt chunk size of 52, found: 60"},
		{"version", func(b []byte) { binary.LittleEndian.PutUint32(b[40:], 2) }, "unsupported format version: 2"},
		{"type before count", func(b []byte) {
			binary.LittleEndian.PutUint32(b[48:], 9)
			binary.LittleEndian.PutUint32(b[52:], 0)
		}, "unsupported channel type: 9"},
		{"count", func(b []byte) { binary.LittleEndian.PutUint32(b[52:], 7) }, "unsupported channel count: 7"},
	}
	for _, tc := range cases {
		b := dsfBytes(1000, 2822400, 100)
		tc.mutate(b)
		_, err := DsfFileReadFrom(bytes.NewReader(b), meta.NewParseOptions())
		if err == nil || errors.Unwrap(err) == nil || errors.Unwrap(err).Error() != tc.want {
			t.Fatalf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// A chunk size below the 12-byte prefix is a size mismatch (Rust `read_chunk`).
func TestDsfChunkTooSmall(t *testing.T) {
	b := dsfBytes(1000, 2822400, 100)
	binary.LittleEndian.PutUint64(b[4:], 11)
	_, err := DsfFileReadFrom(bytes.NewReader(b), meta.NewParseOptions())
	var sm *meta.SizeMismatchError
	if !errors.As(err, &sm) {
		t.Fatalf("error = %v, want SizeMismatchError", err)
	}
}
