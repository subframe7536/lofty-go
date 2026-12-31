package ogg

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// oggTestPageSerial is oggTestPage with a different logical stream serial.
func oggTestPageSerial(serial, seq uint32, granule uint64, pkts [][]byte) []byte {
	b := oggTestPage(seq, granule, 0, pkts)
	binary.LittleEndian.PutUint32(b[14:], serial)
	return b
}

func oggTestSpecHeaders() []byte {
	var file []byte
	file = append(file, oggTestPage(0, 0, oggPageBOS, [][]byte{oggTestVorbisIdent()})...)
	return append(file, oggTestPage(1, 0, 0, [][]byte{oggTestVorbisComment("v"), oggTestSetup()})...)
}

func oggTestDuration(t *testing.T, file []byte) time.Duration {
	t.Helper()
	props, _, _, err := oggReadTagged(bytes.NewReader(file), meta.NewParseOptions())
	if err != nil {
		t.Fatalf("oggReadTagged: %v", err)
	}
	return props.Duration
}

// A last page with granule position -1 (no packet ends on it) is skipped in
// favour of the previous page with a valid granule.
func TestOggLastPageGranuleMinusOneIsSkipped(t *testing.T) {
	file := oggTestSpecHeaders()
	file = append(file, oggTestPage(2, 88200, 0, [][]byte{{0xAA}})...)
	file = append(file, oggTestPage(3, math.MaxUint64, 0, [][]byte{{0xBB}})...)
	file = append(file, oggTestPage(4, math.MaxUint64, 0, [][]byte{{0xCC}})...)

	if got := oggTestDuration(t, file); got != 2*time.Second {
		t.Fatalf("duration = %v, want 2s", got)
	}
}

// With no page carrying a valid granule, the duration is unknown.
func TestOggAllGranulesMinusOneGivesUnknownDuration(t *testing.T) {
	var file []byte
	file = append(file, oggTestPage(0, 0, oggPageBOS, [][]byte{oggTestVorbisIdent()})...)
	file = append(file, oggTestPage(1, math.MaxUint64, 0, [][]byte{oggTestVorbisComment("v"), oggTestSetup()})...)
	file = append(file, oggTestPage(2, math.MaxUint64, 0, [][]byte{{0xAA}})...)

	if got := oggTestDuration(t, file); got != 0 {
		t.Fatalf("duration = %v, want 0 (unknown)", got)
	}
}

// Pages of another multiplexed logical stream must not set the duration.
func TestOggMultiplexedSerialIgnored(t *testing.T) {
	file := oggTestSpecHeaders()
	file = append(file, oggTestPage(2, 88200, 0, [][]byte{{0xAA}})...)
	// Another stream with a much larger granule, interleaved after.
	file = append(file, oggTestPageSerial(2, 0, 44100*100, [][]byte{{0xBB}})...)
	file = append(file, oggTestPageSerial(2, 1, 44100*200, [][]byte{{0xCC}})...)

	if got := oggTestDuration(t, file); got != 2*time.Second {
		t.Fatalf("duration = %v, want 2s", got)
	}
}

// Both rules combined: the foreign stream's pages and a -1 page of the main
// stream are skipped.
func TestOggMultiplexedSerialAndMinusOne(t *testing.T) {
	file := oggTestSpecHeaders()
	file = append(file, oggTestPage(2, 44100, 0, [][]byte{{0xAA}})...)
	file = append(file, oggTestPageSerial(2, 0, 44100*100, [][]byte{{0xBB}})...)
	file = append(file, oggTestPage(3, math.MaxUint64, 0, [][]byte{{0xCC}})...)
	file = append(file, oggTestPageSerial(2, 1, 44100*200, [][]byte{{0xDD}})...)

	if got := oggTestDuration(t, file); got != time.Second {
		t.Fatalf("duration = %v, want 1s", got)
	}
}

// A file whose only later pages belong to another stream has no usable page.
func TestOggOnlyForeignSerialGivesUnknownDuration(t *testing.T) {
	file := oggTestSpecHeaders()
	file = append(file, oggTestPageSerial(9, 0, 44100*100, [][]byte{{0xBB}})...)

	if got := oggTestDuration(t, file); got != 0 {
		t.Fatalf("duration = %v, want 0 (unknown)", got)
	}
}
