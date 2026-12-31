package wavpack

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/testutil"
)

const (
	// DSD flag + initial + final block, sample rate index 10 (48000 Hz).
	wvtDSDInitialFinal = 0x80000000 | 0x800 | 0x1000 | 10<<23
	wvtDSDInitial      = 0x80000000 | 0x800 | 10<<23
	wvtDSDFinal        = 0x80000000 | 0x1000 | 10<<23
)

// wvtBlock builds one WavPack block (32-byte header + content).
func wvtBlock(flags, total, samples uint32, content []byte) []byte {
	b := make([]byte, 32+len(content))
	copy(b, "wvpk")
	binary.LittleEndian.PutUint32(b[4:], uint32(24+len(content)))
	binary.LittleEndian.PutUint16(b[8:], 0x410)
	binary.LittleEndian.PutUint32(b[12:], total)
	binary.LittleEndian.PutUint32(b[20:], samples)
	binary.LittleEndian.PutUint32(b[24:], flags)
	copy(b[32:], content)
	return b
}

func wvtRead(t *testing.T, data []byte, mode meta.ParsingMode) (*WavPackFile, error) {
	t.Helper()
	po := meta.NewParseOptions()
	po.ParsingMode = mode
	return WavPackFileReadFrom(bytes.NewReader(data), po)
}

// wvtChannelMask returns the channel mask as the generic FileProperties
// reports it (a zero mask is "no mask").
func wvtChannelMask(f *WavPackFile) (uint32, bool) {
	fp := f.Properties.FileProperties()
	m, ok := fp.ChannelMask().Get()
	return uint32(m), ok
}

func TestWvMultichannelSubBlockCursor(t *testing.T) {
	for _, tc := range []struct {
		flags    uint32
		content  []byte
		rate     uint32
		channels uint16
		mask     uint32
	}{
		{10<<23 | wvFlagInitialBlock, []byte{0x0d, 1, 6, 0x3f}, 48000, 6, 0x3f},
		{wvtDSDInitial, []byte{0x4d, 2, 4, 0xfd, 0x47, 0, 0x0e, 1, 3, 0}, 384000, 4, 18429},
	} {
		data := wvtBlock(tc.flags, 1000, 1000, tc.content)
		if tc.flags == wvtDSDInitial {
			data = append(data, wvtBlock(wvtDSDFinal, 1000, 1000, []byte{0x0e, 1, 3, 0})...)
		} else {
			data = append(data, wvtBlock(10<<23|wvFlagFinalBlock, 1000, 1000, nil)...)
		}
		f, err := wvtRead(t, data, meta.ParsingModeStrict)
		if err != nil {
			t.Fatal(err)
		}
		if mask, ok := wvtChannelMask(f); !ok || mask != tc.mask || f.Properties.SampleRate != tc.rate || f.Properties.Channels != tc.channels {
			t.Fatalf("unexpected properties %+v", f.Properties)
		}
	}
}

// Two blocks: the first sets a stereo-ish mask, the second's multichannel
// element sets mask 0. Rust assigns the mask unconditionally, and FileProperties
// maps ChannelMask(0) to None.
func TestWvZeroChannelMaskOverwrites(t *testing.T) {
	first := []byte{0x0D, 0x01, 0x02, 0x03, 0x00, 0x00}
	second := []byte{0x0D, 0x01, 0x02, 0x00, 0x00, 0x00}
	data := append(wvtBlock(wvtDSDInitial, 2000, 1000, first), wvtBlock(wvtDSDFinal, 2000, 1000, second)...)
	f, err := wvtRead(t, data, meta.ParsingModeBestAttempt)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := wvtChannelMask(f); ok {
		t.Fatalf("channel mask = %d, want none (zero mask overwrites the earlier one)", m)
	}
}

// Rust wavpack/read.rs has no up-front "wvpk" check; properties.rs breaks on
// the first non-wvpk block in non-strict modes and errors in Strict. Hand-traced
// results for 64 bytes of 'x':
//
//	properties off: Ok in every mode
//	properties on, Strict: error
//	properties on, BestAttempt/Relaxed: Ok with empty properties
func TestWvNoWvpkMagic(t *testing.T) {
	junk := bytes.Repeat([]byte("x"), 64)
	for _, mode := range []meta.ParsingMode{meta.ParsingModeStrict, meta.ParsingModeBestAttempt, meta.ParsingModeRelaxed} {
		for _, readProps := range []bool{false, true} {
			po := meta.NewParseOptions()
			po.ParsingMode = mode
			po.ReadProperties = readProps
			f, err := WavPackFileReadFrom(bytes.NewReader(junk), po)
			wantErr := readProps && mode == meta.ParsingModeStrict
			if (err != nil) != wantErr {
				t.Fatalf("mode=%v readProps=%v: err=%v, want error=%v", mode, readProps, err, wantErr)
			}
			if err == nil && f.Properties.SampleRate != 0 {
				t.Fatalf("mode=%v readProps=%v: expected empty properties", mode, readProps)
			}
		}
	}
}

// Rust wavpack/tests: non_standard_rate.wv (taglib test_wavpack.rs)
// asserts audio_bitrate == 0 for this fixture.
func TestWvNonStandardRateProperties(t *testing.T) {
	path := testutil.Path("lofty-rs", "lofty", "tests", "taglib", "data", "non_standard_rate.wv")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("fixture missing: %v", err)
	}
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	f, err := WavPackFileReadFrom(fh, meta.NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Properties.Duration.Milliseconds(); got != 3675 {
		t.Errorf("duration = %d ms, want 3675", got)
	}
	if f.Properties.AudioBitrate != 0 {
		t.Errorf("audio bitrate = %d, want 0", f.Properties.AudioBitrate)
	}
	if f.Properties.Channels != 2 || f.Properties.BitDepth != 16 || !f.Properties.IsLossless {
		t.Errorf("props = %+v", f.Properties)
	}
}

// Rust stores the channel count as a u16 ("unlimited" streams) and truncates
// to u8 only in `From<WavPackProperties> for FileProperties`.
func TestWvChannelsAreU16(t *testing.T) {
	// ID_MULTICHANNEL, 6-byte element (libwavpack layout): b0 = 44, b1 = stream
	// count, b2 low nibble = 1 (channel count high bits), so (44|1<<8)+1 = 301
	// channels, followed by a 24-bit mask.
	first := []byte{0x0D, 0x03, 0x2C, 0x00, 0x01, 0x03, 0x00, 0x00}
	data := append(wvtBlock(wvtDSDInitial, 2000, 1000, first), wvtBlock(wvtDSDFinal, 2000, 1000, nil)...)
	f, err := wvtRead(t, data, meta.ParsingModeBestAttempt)
	if err != nil {
		t.Fatal(err)
	}
	if f.Properties.Channels != 301 {
		t.Fatalf("channels = %d, want 301", f.Properties.Channels)
	}
	if got := f.GetProperties().Channels().OrZero(); got != uint8(301&0xFF) {
		t.Fatalf("generic channels = %d, want %d", got, uint8(301&0xFF))
	}
}

// Rust computes duration/bitrate with saturating casts; a huge stream must not
// depend on the platform's float-to-int conversion.
func TestWvBitrateSaturates(t *testing.T) {
	// One sample at 192 kHz (~5 µs) over a 5 MiB stream: the bitrate overflows u32.
	flags := uint32(0x800 | 0x1000 | 14<<23) // initial + final, rate index 14
	data := append(wvtBlock(flags, 1, 1, nil), make([]byte, 5<<20)...)
	f, err := wvtRead(t, data, meta.ParsingModeBestAttempt)
	if err != nil {
		t.Fatal(err)
	}
	if f.Properties.AudioBitrate != math.MaxUint32 || f.Properties.OverallBitrate != math.MaxUint32 {
		t.Fatalf("bitrates = %d/%d, want saturated", f.Properties.AudioBitrate, f.Properties.OverallBitrate)
	}
}

// libwavpack read_channel_info: payloads of 2..5 bytes carry the channel
// count in b0 (no +1) and a little-endian mask; 6 and 7 bytes use
// channels = (b0 | (b2&0x0F)<<8) + 1 with the mask at b3...
func TestWvChannelInfoLayouts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		payload  []byte
		channels uint16
		mask     uint32
	}{
		{"N2", []byte{6, 0x3f}, 6, 0x3f},
		{"N3", []byte{2, 0x03, 0x01}, 2, 0x103},
		{"N4", []byte{8, 0x01, 0x02, 0x03}, 8, 0x030201},
		{"N5", []byte{8, 0x01, 0x02, 0x03, 0x04}, 8, 0x04030201},
		{"N6", []byte{5, 0x00, 0x00, 0x3f, 0x00, 0x00}, 6, 0x3f},
		// 300 channels: stored value 299 = 0x12B, low byte in b0, high nibble in b2.
		{"N6 300ch", []byte{0x2B, 0x07, 0x71, 0x01, 0x02, 0x03}, 300, 0x030201},
		{"N7", []byte{0x2B, 0x00, 0x01, 0x01, 0x02, 0x03, 0x04}, 300, 0x04030201},
		{"N7 stream bits ignored", []byte{1, 0xFF, 0xF0, 0x03, 0, 0, 0}, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := len(tc.payload)
			body := append([]byte(nil), tc.payload...)
			id := byte(wvIDMultichannel)
			if n%2 == 1 {
				id |= wvIDFlagOddSize
				body = append(body, 0)
			}
			content := append([]byte{id, byte(len(body) / 2)}, body...)
			// Following sub-block: non-standard sample rate 123456.
			content = append(content, wvIDNonStandardSampleRate, 2, 0x40, 0xE2, 0x01, 0)
			var p WavPackProperties
			if err := wvExtendedMetaInfo(content, &p, meta.ParsingModeStrict); err != nil {
				t.Fatal(err)
			}
			if p.Channels != tc.channels {
				t.Fatalf("channels = %d, want %d", p.Channels, tc.channels)
			}
			if m, ok := p.ChannelMask.Get(); !ok || uint32(m) != tc.mask {
				t.Fatalf("mask = %#x (%v), want %#x", uint32(m), ok, tc.mask)
			}
			if p.SampleRate != 123456 {
				t.Fatalf("following sub-block not parsed: sample rate = %d", p.SampleRate)
			}
		})
	}
}

func TestWvChannelInfoInvalidSizes(t *testing.T) {
	for _, n := range []int{1, 8} {
		body := make([]byte, n+n%2)
		id := byte(wvIDMultichannel)
		if n%2 == 1 {
			id |= wvIDFlagOddSize
		}
		content := append([]byte{id, byte(len(body) / 2)}, body...)
		var p WavPackProperties
		if err := wvExtendedMetaInfo(content, &p, meta.ParsingModeStrict); err == nil {
			t.Fatalf("N=%d: expected error", n)
		}
	}
}
