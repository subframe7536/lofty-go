package ape

import (
	"bytes"
	"encoding/binary"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// legacyApeHeader builds the version/header bytes for APE versions < 3980.
func legacyApeHeader(version, level uint16, rate, totalFrames, finalBlocks uint32) []byte {
	b := binary.LittleEndian.AppendUint16(nil, version)
	h := make([]byte, 26)
	binary.LittleEndian.PutUint16(h[0:], level)
	binary.LittleEndian.PutUint16(h[4:], 2)
	binary.LittleEndian.PutUint32(h[6:], rate)
	binary.LittleEndian.PutUint32(h[18:], totalFrames)
	binary.LittleEndian.PutUint32(h[22:], finalBlocks)
	return append(b, h...)
}

// modernApeHeader builds the bytes for versions >= 3980.
func modernApeHeader(version uint16, rate, blocksPerFrame, totalFrames, finalBlocks uint32) []byte {
	b := binary.LittleEndian.AppendUint16(nil, version)
	d := make([]byte, 46)
	binary.LittleEndian.PutUint32(d[2:], 52)
	b = append(b, d...)
	h := make([]byte, 24)
	binary.LittleEndian.PutUint32(h[4:], blocksPerFrame)
	binary.LittleEndian.PutUint32(h[8:], finalBlocks)
	binary.LittleEndian.PutUint32(h[12:], totalFrames)
	binary.LittleEndian.PutUint16(h[16:], 16)
	binary.LittleEndian.PutUint16(h[18:], 2)
	binary.LittleEndian.PutUint32(h[20:], rate)
	return append(b, h...)
}

func apeMillis(t *testing.T, data []byte) uint64 {
	t.Helper()
	p, err := apeReadProperties(bytes.NewReader(data), 1000, 2000, meta.ParsingModeStrict)
	if err != nil {
		t.Fatal(err)
	}
	return uint64(p.Duration.Milliseconds())
}

// The (totalFrames-1) full frames count even when the final frame has 0 or 1 blocks.
func TestApeTotalSamplesWithTinyFinalFrame(t *testing.T) {
	const rate = 44100
	for _, final := range []uint32{0, 1, 2} {
		want := uint64((uint64(2)*73728*4 + uint64(final)) * 1000 * 1 / rate)
		got := apeMillis(t, legacyApeHeader(3950, 0, rate, 3, final))
		if diff := int64(got) - int64(want); diff < -1 || diff > 1 {
			t.Errorf("legacy final=%d: got %dms want ~%dms", final, got, want)
		}
		want = uint64((uint64(2)*1000 + uint64(final)) * 1000 / rate)
		got = apeMillis(t, modernApeHeader(3990, rate, 1000, 3, final))
		if diff := int64(got) - int64(want); diff < -1 || diff > 1 {
			t.Errorf("modern final=%d: got %dms want ~%dms", final, got, want)
		}
	}
}

// Single frame: only the final frame contributes.
func TestApeSingleFrame(t *testing.T) {
	if got := apeMillis(t, modernApeHeader(3990, 1000, 5000, 1, 500)); got != 500 {
		t.Fatalf("got %dms want 500ms", got)
	}
}

// Versions 3800-3899 use 73728 blocks per frame only for compression level
// 4000 exactly (not for levels above it); otherwise 9216.
func TestApeBlocksPerFrameByVersionAndLevel(t *testing.T) {
	const rate = 1000
	cases := []struct {
		version, level uint16
		blocks         uint64
	}{
		{3850, 4000, 73728},
		{3850, 5000, 9216},
		{3850, 3000, 9216},
		{3899, 5000, 9216},
		{3900, 5000, 73728},
		{3949, 1000, 73728},
		{3950, 1000, 73728 * 4},
		{3700, 4000, 9216},
	}
	for _, c := range cases {
		// 2 frames, final frame 0 blocks: duration is one full frame.
		got := apeMillis(t, legacyApeHeader(c.version, c.level, rate, 2, 0))
		if want := c.blocks * 1000 / rate; got != want {
			t.Errorf("version %d level %d: got %dms want %dms", c.version, c.level, got, want)
		}
	}
}
