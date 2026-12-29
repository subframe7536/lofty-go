package id3v2

import (
	"bytes"
	"compress/zlib"
	"hash/crc32"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// These tests cover deliberate deviations from upstream lofty-rs write
// behavior (see "Intentional deviations" in AGENTS.md). Each one writes a tag
// and reads it back through the native parser.

func fixesWriteOpts(v23 bool) meta.WriteOptions {
	wo := noPadding()
	wo.UseID3v23 = v23
	return wo
}

func fixesTag(t *testing.T, flags Id3v2TagFlags, v23 bool) []byte {
	t.Helper()
	tag := NewId3v2Tag()
	tag.SetArtist("Foo artist")
	tag.SetFlags(flags)
	return dumpTag(t, tag, fixesWriteOpts(v23))
}

func fixesRead(t *testing.T, data []byte) (Id3v2Header, *Id3v2Tag) {
	t.Helper()
	opts := meta.NewParseOptions()
	opts.ParsingMode = meta.ParsingModeStrict
	r := bytes.NewReader(data)
	h, err := ParseId3v2Header(r, opts)
	if err != nil {
		t.Fatalf("ParseId3v2Header: %v", err)
	}
	tag, err := ParseId3v2Tag(r, h, opts)
	if err != nil {
		t.Fatalf("ParseId3v2Tag: %v", err)
	}
	return h, tag
}

// (a) The extended header flag must be set when an extended header is written.
func TestWriteSetsExtendedHeaderFlag(t *testing.T) {
	restrictions := &TagRestrictions{Size: TagSizeS64F128K, TextEncoding: true}
	cases := []struct {
		name  string
		v23   bool
		flags Id3v2TagFlags
	}{
		{"v4 crc", false, Id3v2TagFlags{Crc: true}},
		{"v4 restrictions", false, Id3v2TagFlags{Restrictions: restrictions}},
		{"v4 crc+restrictions", false, Id3v2TagFlags{Crc: true, Restrictions: restrictions}},
		{"v3 crc", true, Id3v2TagFlags{Crc: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := fixesTag(t, tc.flags, tc.v23)
			if data[5]&0x40 == 0 {
				t.Fatalf("header flags = %08b, extended header bit not set", data[5])
			}
			h, tag := fixesRead(t, data)
			if h.Flags.Crc != tc.flags.Crc {
				t.Fatalf("Crc = %v, want %v", h.Flags.Crc, tc.flags.Crc)
			}
			if (h.Flags.Restrictions != nil) != (tc.flags.Restrictions != nil) {
				t.Fatalf("restrictions = %v", h.Flags.Restrictions)
			}
			if r := h.Flags.Restrictions; r != nil && r.AsByte() != tc.flags.Restrictions.AsByte() {
				t.Fatalf("restrictions byte = %02x", r.AsByte())
			}
			if got := tag.Artist(); got != "Foo artist" {
				t.Fatalf("artist = %q", got)
			}
		})
	}

	// No extended header: the bit stays clear.
	if data := fixesTag(t, Id3v2TagFlags{}, false); data[5]&0x40 != 0 {
		t.Fatalf("flag set without an extended header: %08b", data[5])
	}
}

// (b) ID3v2.3 header flag bits.
func TestWriteV23HeaderFlagBits(t *testing.T) {
	if got := (Id3v2TagFlags{Experimental: true}).AsId3v23Byte(); got != 0x20 {
		t.Fatalf("experimental = %#x, want 0x20", got)
	}
	if got := (Id3v2TagFlags{Footer: true}).AsId3v23Byte(); got != 0 {
		t.Fatalf("footer = %#x, want 0 (v2.3 has no footer)", got)
	}
	if got := (Id3v2TagFlags{Unsynchronisation: true}).AsId3v23Byte(); got != 0x80 {
		t.Fatalf("unsynchronisation = %#x, want 0x80", got)
	}

	data := fixesTag(t, Id3v2TagFlags{Experimental: true, Footer: true}, true)
	if data[5] != 0x20 {
		t.Fatalf("header flags = %#x, want 0x20", data[5])
	}
	if bytes.Contains(data, []byte("3DI")) {
		t.Fatal("ID3v2.3 tag was written with a footer")
	}
	h, tag := fixesRead(t, data)
	if !h.Flags.Experimental || h.Flags.Footer {
		t.Fatalf("flags = %+v", h.Flags)
	}
	if int(h.FullTagSize()) != len(data) {
		t.Fatalf("FullTagSize = %d, len = %d", h.FullTagSize(), len(data))
	}
	if tag.Artist() != "Foo artist" {
		t.Fatalf("artist = %q", tag.Artist())
	}
}

// The writer never unsynchronises content, so it must not claim to have.
func TestWriteDropsUnsynchronisationFlag(t *testing.T) {
	for _, v23 := range []bool{false, true} {
		data := fixesTag(t, Id3v2TagFlags{Unsynchronisation: true}, v23)
		if data[5]&0x80 != 0 {
			t.Fatalf("v23=%v: unsynchronisation bit written without unsynchronised content", v23)
		}
	}
}

func TestWriteEncryptedFrameLayout(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		v23, compressed, grouped, dli bool
		prefix                        []byte
	}{
		{"v23", true, false, false, false, []byte{0x81}},
		{"v23 grouped", true, false, true, true, []byte{0x81, 7}},
		{"v23 compressed", true, true, true, true, []byte{0, 0, 0, 129, 0x81, 7}},
		{"v24", false, false, false, true, []byte{0x81, 0, 0, 1, 1}},
		{"v24 no DLI", false, false, false, false, []byte{0x81}},
		{"v24 grouped", false, false, true, true, []byte{7, 0x81, 0, 0, 1, 1}},
		{"v24 compressed", false, true, true, true, []byte{7, 0x81, 0, 0, 1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags := FrameFlags{Encryption: meta.Some(byte(0x81)), Compression: tc.compressed}
			if tc.grouped {
				flags.GroupingIdentity = meta.Some(byte(7))
			}
			if tc.dli {
				flags.DataLengthIndicator = meta.Some(uint32(129))
			}
			tag := NewId3v2Tag()
			data := []byte{1, 2, 3, 4, 5}
			f := NewBinaryFrame(FrameIdValid("XENC"), data)
			f.SetFlags(flags)
			tag.Frames.Push(f)
			tag.SetTitle("after")
			opts := fixesWriteOpts(tc.v23)
			out := dumpTag(t, tag, opts)
			want := rtCat(tc.prefix, data)
			if !bytes.HasPrefix(out[20:], want) || !bytes.Equal(out[14:18], rtSynch(len(want))) {
				t.Fatalf("frame bytes %x, want payload %x", out[10:], want)
			}
			_, back := fixesRead(t, out)
			if tc.v23 && !tc.compressed {
				flags.DataLengthIndicator = meta.None[uint32]()
			}
			got, ok := back.Frames.Get(f.ID()).(*BinaryFrame)
			if !ok || got.Flags() != flags || !bytes.Equal(got.Data, data) || rtText(t, back) != "after" {
				t.Fatalf("unexpected encrypted frame or following title: %#v", got)
			}
			if !bytes.Equal(dumpTag(t, back, opts), out) {
				t.Fatal("second write changed bytes")
			}
		})
	}
}

func TestWriteV4CrcIncludesPadding(t *testing.T) {
	tag := NewId3v2Tag()
	tag.SetTitle("crc")
	tag.SetFlags(Id3v2TagFlags{Crc: true})
	data := dumpTag(t, tag, meta.NewWriteOptions())
	var got uint32
	for _, b := range data[17:22] {
		got = got<<7 | uint32(b)
	}
	if want := crc32.ChecksumIEEE(data[22:]); got != want {
		t.Fatalf("CRC = %x, want %x", got, want)
	}
}

// (d) A frame read as compressed is written as plain content with matching flags.
func TestWriteClearsCompressionFlag(t *testing.T) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	plain := append([]byte{3}, "Compressed title"...)
	_, _ = zw.Write(plain)
	_ = zw.Close()

	dli := rtSynch(len(plain))
	content := append(append([]byte{}, dli...), z.Bytes()...)
	// v2.4: compression 0x0008 | data length indicator 0x0001
	data := rtTag(4, 0, rtFrame("TIT2", 0x0009, content, true))
	_, tag := fixesRead(t, data)
	if got := rtText(t, tag); got != "Compressed title" {
		t.Fatalf("read title = %q", got)
	}
	if !tag.Frames.Get(FrameIdValid("TIT2")).Flags().Compression {
		t.Fatal("precondition: parsed frame should carry the compression flag")
	}

	for _, v23 := range []bool{false, true} {
		out := dumpTag(t, tag, fixesWriteOpts(v23))
		// First frame header starts at byte 10; flags are at 18..20.
		fl := uint16(out[18])<<8 | uint16(out[19])
		if v23 && fl&0x0080 != 0 || !v23 && fl&0x0009 != 0 {
			t.Fatalf("v23=%v: frame flags = %#04x, compression/DLI still set", v23, fl)
		}
		_, back := fixesRead(t, out)
		if got := rtText(t, back); got != "Compressed title" {
			t.Fatalf("v23=%v: round trip title = %q", v23, got)
		}
		if f := back.Frames.Get(FrameIdValid("TIT2")).Flags(); f.Compression || f.DataLengthIndicator.IsSome() {
			t.Fatalf("v23=%v: flags after round trip = %+v", v23, f)
		}
	}
}

// (e) The v2.4 CRC covers everything after the extended header, also when
// restrictions are present.
func TestWriteV4CrcOffsetWithRestrictions(t *testing.T) {
	flags := Id3v2TagFlags{Crc: true, Restrictions: &TagRestrictions{Size: TagSizeS32F4K}}
	data := fixesTag(t, flags, false)
	// 10 header + 6 ext header + 6 crc + 2 restrictions
	const contentStart = 24
	want := crc32.ChecksumIEEE(data[contentStart:])
	var got uint32
	for i := 0; i < 5; i++ {
		got |= uint32(data[17+i]&0x7F) << ((4 - i) * 7)
	}
	if got != want {
		t.Fatalf("stored crc = %#08x, want crc of content from byte %d = %#08x", got, contentStart, want)
	}
	if _, tag := fixesRead(t, data); tag.Artist() != "Foo artist" {
		t.Fatalf("artist = %q", tag.Artist())
	}
}

// (f) FullTagSize matches the bytes the tag occupies and what LocateId3v2 sees.
func TestFullTagSizeMatchesWrittenTag(t *testing.T) {
	cases := []struct {
		name  string
		v23   bool
		flags Id3v2TagFlags
	}{
		{"v4 plain", false, Id3v2TagFlags{}},
		{"v4 crc", false, Id3v2TagFlags{Crc: true}},
		{"v4 crc+restrictions+footer", false, Id3v2TagFlags{Crc: true, Restrictions: &TagRestrictions{}, Footer: true}},
		{"v3 crc", true, Id3v2TagFlags{Crc: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := fixesTag(t, tc.flags, tc.v23)
			trailer := []byte("AUDIO")
			file := append(append([]byte{}, data...), trailer...)

			res, err := LocateId3v2(bytes.NewReader(file), true, meta.NewParseOptions())
			if err != nil || res == nil {
				t.Fatalf("LocateId3v2: %v, %v", res, err)
			}
			if int(res.Header.FullTagSize()) != len(data) {
				t.Fatalf("FullTagSize = %d, tag is %d bytes", res.Header.FullTagSize(), len(data))
			}
			tag, err := res.Parse(meta.NewParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			if tag.Artist() != "Foo artist" {
				t.Fatalf("artist = %q", tag.Artist())
			}
		})
	}
}
