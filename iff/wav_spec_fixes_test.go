package iff

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

func wavChunk(id string, body []byte) []byte {
	b := append([]byte(id), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(b, body...)
}

func wavFmt(tag, channels uint16, rate, byteRate uint32, align, bits uint16) []byte {
	var b []byte
	b = binary.LittleEndian.AppendUint16(b, tag)
	b = binary.LittleEndian.AppendUint16(b, channels)
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = binary.LittleEndian.AppendUint32(b, byteRate)
	b = binary.LittleEndian.AppendUint16(b, align)
	b = binary.LittleEndian.AppendUint16(b, bits)
	return b
}

func wavFile(chunks ...[]byte) []byte {
	body := []byte("WAVE")
	for _, c := range chunks {
		body = append(body, c...)
	}
	b := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(b, body...)
}

// 4-bit IMA ADPCM (tag 0x11) with a fact chunk: bits per sample is not a
// multiple of 8, which upstream rejects but the format allows.
func TestWavAdpcm4BitWithFact(t *testing.T) {
	fact := binary.LittleEndian.AppendUint32(nil, 44100*2)
	data := wavFile(
		wavChunk("fmt ", wavFmt(0x11, 1, 44100, 22050, 512, 4)),
		wavChunk("fact", fact),
		wavChunk("data", make([]byte, 1024)),
	)
	f, err := WavFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.Properties.BitDepth != 4 || f.Properties.Channels != 1 || f.Properties.Format != WavFormat(0x11) {
		t.Fatalf("props = %+v", f.Properties)
	}
	if f.Properties.Duration != 2*time.Second {
		t.Fatalf("duration = %v, want 2s", f.Properties.Duration)
	}
}

// PCM must stay byte-aligned.
func TestWavPcmNonByteAlignedStillRejected(t *testing.T) {
	data := wavFile(
		wavChunk("fmt ", wavFmt(1, 1, 44100, 44100, 2, 12)),
		wavChunk("data", make([]byte, 100)),
	)
	if _, err := WavFileReadFrom(bytes.NewReader(data), meta.NewParseOptions()); err == nil {
		t.Fatal("expected error for 12-bit PCM")
	}
}

// Non-PCM with a fact chunk and 0 bits per sample must not divide by zero.
func TestWavNoDivideByZeroForSmallBitDepth(t *testing.T) {
	for _, bits := range []uint16{0, 4} {
		data := wavFile(
			wavChunk("fmt ", wavFmt(0x11, 2, 8000, 4000, 256, bits)),
			wavChunk("fact", binary.LittleEndian.AppendUint32(nil, 8000)),
			wavChunk("data", make([]byte, 512)),
		)
		if _, err := WavFileReadFrom(bytes.NewReader(data), meta.NewParseOptions()); err != nil {
			t.Fatalf("bits=%d: %v", bits, err)
		}
	}
}

// A data chunk larger than the file (truncated, or streamed with size
// 0xFFFFFFFF) is clamped to the bytes present.
func TestWavDataSizeClampedToFile(t *testing.T) {
	for _, declared := range []uint32{1_000_000, 0xFFFFFFFF} {
		fmtc := wavChunk("fmt ", wavFmt(1, 1, 8000, 8000, 1, 8))
		raw := append([]byte("data"), binary.LittleEndian.AppendUint32(nil, declared)...)
		raw = append(raw, make([]byte, 8000)...) // 1 second of 8-bit mono
		data := wavFile(fmtc, raw)
		// RIFF size is also bogus for streamed files.
		binary.LittleEndian.PutUint32(data[4:], 0xFFFFFFFF)
		f, err := WavFileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
		if err != nil {
			t.Fatalf("declared=%#x: %v", declared, err)
		}
		if f.Properties.Duration != time.Second {
			t.Fatalf("declared=%#x: duration = %v, want 1s", declared, f.Properties.Duration)
		}
	}
}
