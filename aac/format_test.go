package aac

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// An undersized frame must not end the search in non-strict mode: Rust's
// find_next_frame resumes scanning after its header and finds the real frames.
func TestUndersizedADTSFrameBeforeValidFrames(t *testing.T) {
	short := []byte{0xFF, 0xF1, 0x50, 0x80, 0x00, 0x00, 0xFC}
	// AAC-LC, 44.1kHz, stereo, frame length 16 (7-byte header + 9 payload)
	valid := append([]byte{0xFF, 0xF1, 0x50, 0x80, 0x02, 0x1F, 0xFC}, make([]byte, 9)...)
	data := append([]byte(nil), short...)
	for range 3 {
		data = append(data, valid...)
	}

	po := meta.NewParseOptions()
	po.ReadTags = false
	f, err := AacFileReadFrom(bytes.NewReader(data), po)
	if err != nil {
		t.Fatalf("relaxed read: %v", err)
	}
	if f.Properties.SampleRate != 44100 || f.Properties.Channels != 2 {
		t.Fatalf("properties = %+v", f.Properties)
	}
}

// Regression test for upstream lofty-rs ec142091 (issue #783):
// ADTS frames whose declared length is shorter than their header (7 or 9 bytes)
// must never infinite-loop, must be skipped in non-strict mode, and must fail
// in strict mode.
func TestUndersizedADTSFrame(t *testing.T) {
	// Valid ADTS sync (0xFFF1: MPEG-4, no CRC), AAC-LC, 44.1kHz (idx 4),
	// stereo (2ch), frame length = 0 (< 7 byte header), repeated twice so the
	// next-header comparison would match if the undersized guard were absent.
	frame := []byte{0xFF, 0xF1, 0x50, 0x80, 0x00, 0x00, 0xFC}
	data := append(append([]byte(nil), frame...), frame...)

	// Non-strict mode: readAdtsHeader returns (nil, nil) instead of looping.
	po := meta.NewParseOptions()
	po.ReadTags = false
	if _, err := AacFileReadFrom(bytes.NewReader(data), po); err == nil {
		t.Fatal("expected error when no valid ADTS frame exists")
	}

	// Strict mode: rejects the undersized frame explicitly.
	strict := meta.NewParseOptions()
	strict.ReadTags = false
	strict.ParsingMode = meta.ParsingModeStrict
	_, err := AacFileReadFrom(bytes.NewReader(data), strict)
	if err == nil {
		t.Fatal("expected strict-mode error for undersized ADTS frame")
	}
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil || !strings.Contains(unwrapped.Error(), "shorter than its header") {
		t.Fatalf("strict error = %v (unwrapped: %v), want substring %q", err, unwrapped, "shorter than its header")
	}
}

func TestADTSSampleAccounting(t *testing.T) {
	frame := func(length, blocks int) []byte {
		data := make([]byte, length)
		copy(data, []byte{0xff, 0xf1, 0x4c, 0x80, byte(length >> 3), byte(length<<5) | 0x1f, 0xfc | byte(blocks-1)})
		return data
	}
	for _, tc := range []struct {
		name   string
		frames []byte
		ms     int64
		kbps   uint32
	}{
		{"single", frame(128, 1), 21, 48},
		{"vbr", append(frame(128, 1), frame(384, 1)...), 43, 96},
		{"multiple blocks", append(frame(256, 2), frame(128, 1)...), 64, 48},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), tc.frames...)
			input = append(input, append([]byte("TAG"), make([]byte, 125)...)...)
			for _, tags := range []bool{false, true} {
				opts := meta.NewParseOptions()
				opts.ReadTags = tags
				f, err := AacFileReadFrom(bytes.NewReader(input), opts)
				if err != nil {
					t.Fatal(err)
				}
				if f.Properties.Duration.Milliseconds() != tc.ms || f.Properties.AudioBitrate != tc.kbps || f.Properties.OverallBitrate <= tc.kbps {
					t.Fatalf("properties: %+v", f.Properties)
				}
			}
		})
	}
}

func TestADTSPartialFrameAndVariableFlags(t *testing.T) {
	// A complete 128-byte frame followed by a CRC-protected frame, then a
	// truncated one. The home bit and copyright ID bit are independent.
	frame := make([]byte, 128)
	copy(frame, []byte{0xff, 0xf1, 0x4c, 0x90, 0x10, 0x1f, 0xfc})
	second := bytes.Clone(frame)
	second[1], second[3] = 0xf0, 0x88
	data := append(bytes.Clone(frame), second...)
	data = append(data, frame[:35]...)
	opts := meta.NewParseOptions()
	f, err := AacFileReadFrom(bytes.NewReader(data), opts)
	if err != nil {
		t.Fatal(err)
	}
	if f.Properties.Duration.Milliseconds() != 43 || f.Properties.Copyrighted {
		t.Fatalf("unexpected properties %+v", f.Properties)
	}
	opts.ParsingMode = meta.ParsingModeStrict
	if _, err := AacFileReadFrom(bytes.NewReader(data), opts); err == nil {
		t.Fatal("strict mode accepted a truncated final frame")
	}
}
