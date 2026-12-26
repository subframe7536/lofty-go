package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/big"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

func testBox(name string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out, uint32(8+len(body)))
	copy(out[4:], mp4NameFromKey(name))
	return append(out, body...)
}

func testDataBox(code uint32, payload []byte) []byte {
	hdr := []byte{0, byte(code >> 16), byte(code >> 8), byte(code), 0, 0, 0, 0}
	return testBox("data", hdr, payload)
}

func TestIlstRemoveRemovesAllMatching(t *testing.T) {
	ident := FourccIdent("©nam")
	l := &Ilst{atoms: []Atom{
		{ident, []AtomData{{Kind: AtomDataUTF8, Text: "a"}}},
		{FourccIdent("©alb"), []AtomData{{Kind: AtomDataUTF8, Text: "b"}}},
		{ident, []AtomData{{Kind: AtomDataUTF8, Text: "c"}}},
	}}
	l.Remove(ident)
	if l.Len() != 1 || l.Get(ident) != nil || l.Get(FourccIdent("©alb")) == nil {
		t.Fatalf("atoms after Remove = %+v", l.atoms)
	}
}

func TestIlstRemovePicturesRemovesEveryPictureAtom(t *testing.T) {
	pic := AtomData{Kind: AtomDataPicture}
	l := &Ilst{atoms: []Atom{
		{FourccIdent("covr"), []AtomData{pic}},
		{FourccIdent("©nam"), []AtomData{{Kind: AtomDataUTF8, Text: "a"}}},
		{FreeformIdent("m", "n"), []AtomData{pic}},
	}}
	l.RemovePictures()
	if l.Len() != 1 || l.Get(FourccIdent("©nam")) == nil {
		t.Fatalf("atoms after RemovePictures = %+v", l.atoms)
	}
}

func TestIlstTagSplitRemovesAllRtng(t *testing.T) {
	rtng := FourccIdent("rtng")
	l := &Ilst{atoms: []Atom{
		{rtng, []AtomData{{Kind: AtomDataSignedInt, Int: 1}}},
		{rtng, []AtomData{{Kind: AtomDataSignedInt, Int: 2}}},
	}}
	tag := l.Tag() // PreserveFormatSpecificItems defaults to true
	if v, ok := tag.GetString(meta.ItemKeyParentalAdvisory); !ok || v != "1" {
		t.Fatalf("ParentalAdvisory = %q, %v", v, ok)
	}
	if comp, ok := tag.CompanionTag().(*Ilst); ok && comp.Contains(rtng) {
		t.Fatalf("companion still has rtng: %+v", comp.atoms)
	}
}

func TestIlstSetFlagFalseRemoves(t *testing.T) {
	ident := FourccIdent("cpil")
	l := NewIlst()
	l.SetFlag(ident, true)
	if v, ok := l.GetFlag(ident); !ok || !v {
		t.Fatal("flag not set")
	}
	l.SetFlag(ident, false)
	if l.Contains(ident) {
		t.Fatal("false flag should remove the atom")
	}
}

func TestIlstRemoveTotals(t *testing.T) {
	pair := func(fourcc string, num, tot uint16) *Ilst {
		l := NewIlst()
		d := []byte{0, 0, byte(num >> 8), byte(num), byte(tot >> 8), byte(tot)}
		l.atoms = append(l.atoms, Atom{FourccIdent(fourcc), []AtomData{{Kind: AtomDataUnknown, Data: d}}})
		return l
	}

	l := pair("trkn", 3, 10)
	l.RemoveTrackTotal()
	if n, ok := l.Track(); !ok || n != 3 {
		t.Fatalf("track = %d, %v", n, ok)
	}
	if tot, _ := l.TrackTotal(); tot != 0 {
		t.Fatalf("track total = %d", tot)
	}

	l = pair("disk", 2, 4)
	l.RemoveDiskTotal()
	if n, ok := l.Disk(); !ok || n != 2 {
		t.Fatalf("disk = %d, %v", n, ok)
	}
	if tot, _ := l.DiskTotal(); tot != 0 {
		t.Fatalf("disk total = %d", tot)
	}

	// No existing atom: nothing is created.
	empty := NewIlst()
	empty.RemoveTrackTotal()
	empty.RemoveDiskTotal()
	if !empty.IsEmpty() {
		t.Fatalf("atoms = %+v", empty.atoms)
	}

	// An atom whose data isn't a readable pair has no number: it is removed.
	odd := NewIlst()
	odd.atoms = append(odd.atoms, Atom{FourccIdent("trkn"), []AtomData{{Kind: AtomDataUTF8, Text: "x"}}})
	odd.RemoveTrackTotal()
	if !odd.IsEmpty() {
		t.Fatalf("atoms = %+v", odd.atoms)
	}
}

func TestIlstAdvisoryRatingRangeAndFallthrough(t *testing.T) {
	rtng := FourccIdent("rtng")
	mk := func(data ...AtomData) *Ilst {
		return &Ilst{atoms: []Atom{{rtng, data}}}
	}

	// 257 must not wrap to 1.
	if r, ok := mk(AtomData{Kind: AtomDataSignedInt, Int: 257}).AdvisoryRating(); ok {
		t.Fatalf("257 produced %v", r)
	}
	if _, ok := mk(AtomData{Kind: AtomDataSignedInt, Int: -1}).AdvisoryRating(); ok {
		t.Fatal("-1 produced a rating")
	}
	// First value invalid -> try the next.
	r, ok := mk(
		AtomData{Kind: AtomDataSignedInt, Int: 9},
		AtomData{Kind: AtomDataUnknown, Data: []byte{2}},
	).AdvisoryRating()
	if !ok || r != AdvisoryRatingClean {
		t.Fatalf("fallthrough rating = %v, %v", r, ok)
	}
	// UnsignedInt is ignored.
	if _, ok := mk(AtomData{Kind: AtomDataUnsignedInt, Uint: 1}).AdvisoryRating(); ok {
		t.Fatal("UnsignedInt must be ignored")
	}
}

func TestIlstDateRequiresUTF8(t *testing.T) {
	l := NewIlst()
	l.atoms = append(l.atoms, Atom{FourccIdent("©day"), []AtomData{{Kind: AtomDataUTF16, Text: "1984"}}})
	if _, ok := l.Date(); ok {
		t.Fatal("UTF-16 ©day must not be accepted")
	}
	l = NewIlst()
	l.atoms = append(l.atoms, Atom{FourccIdent("©day"), []AtomData{{Kind: AtomDataUTF8, Text: "1984"}}})
	if _, ok := l.Date(); !ok {
		t.Fatal("UTF-8 ©day should parse")
	}
}

func TestIlstFromTagDropsUnknownKeyItems(t *testing.T) {
	tag := meta.NewTag(meta.TagTypeMp4Ilst)
	item := meta.NewTagItem(meta.ItemKeyUnknown, meta.ItemValueText("x"))
	item.Description = "abcd"
	tag.PushUnchecked(item)
	free := meta.NewTagItem(meta.ItemKeyUnknown, meta.ItemValueText("y"))
	free.Description = "----:mean:name"
	tag.PushUnchecked(free)
	if l := IlstFromTag(tag); !l.IsEmpty() {
		t.Fatalf("unknown-key items kept: %+v", l.atoms)
	}
}

func TestIlstAtomSizeOverflow(t *testing.T) {
	if _, err := ilstAtomSize(16, math.MaxUint32-16); err != nil {
		t.Fatalf("exact fit: %v", err)
	}
	_, err := ilstAtomSize(16, math.MaxUint32-16+1)
	var tm *meta.TooMuchDataError
	if !errors.As(err, &tm) {
		t.Fatalf("err = %v, want TooMuchDataError", err)
	}
}

func TestIlstParseDataErrorDropsWholeAtom(t *testing.T) {
	good := testDataBox(1, []byte("ok"))
	bad := testDataBox(1, []byte{0xFF, 0xFE})
	body := bytes.Join([][]byte{
		testBox("©nam", good, bad, good),
		testBox("©alb", good),
	}, nil)

	po := meta.NewParseOptions()
	ilst, err := ParseIlst(bytes.NewReader(body), int64(len(body)), po)
	if err != nil {
		t.Fatal(err)
	}
	if ilst.Contains(FourccIdent("©nam")) {
		t.Fatalf("atom with an invalid data child must be dropped: %+v", ilst.atoms)
	}
	if !ilst.Contains(FourccIdent("©alb")) {
		t.Fatalf("following atom lost: %+v", ilst.atoms)
	}
}

func TestMp4AudioBitrateBps(t *testing.T) {
	cases := [][3]uint64{
		{1000, 8, 3},
		{math.MaxUint64, math.MaxUint32, 1},
		{math.MaxUint64, math.MaxUint32, 7},
		{1 << 40, 44100, 123456789},
		{math.MaxUint64 / 3, 48000, math.MaxUint64},
	}
	for _, c := range cases {
		n := new(big.Int).SetUint64(c[0])
		n.Mul(n, big.NewInt(8))
		n.Mul(n, new(big.Int).SetUint64(c[1]))
		n.Quo(n, new(big.Int).SetUint64(c[2]))
		want := uint32(new(big.Int).And(n, big.NewInt(math.MaxUint32)).Uint64())
		if got := mp4AudioBitrateBps(c[0], c[1], c[2]); got != want {
			t.Errorf("mp4AudioBitrateBps(%d,%d,%d) = %d, want %d", c[0], c[1], c[2], got, want)
		}
	}
}

func testFtyp() []byte {
	return testBox("ftyp", []byte("M4A "), []byte{0, 0, 0, 0}, []byte("M4A "))
}

func TestMp4ReadNonFtypIsUnknownFormat(t *testing.T) {
	data := testBox("free", make([]byte, 16))
	_, err := Mp4FileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || !fpe.IsUnknownFormat() {
		t.Fatalf("err = %v, want unknown format", err)
	}
}

func TestMp4ReadMissingMoov(t *testing.T) {
	_, err := Mp4FileReadFrom(bytes.NewReader(testFtyp()), meta.NewParseOptions())
	var mpe *Mp4ParseError
	if !errors.As(err, &mpe) || mpe.Message != `file does not contain a "moov" atom` {
		t.Fatalf("err = %v, want missing moov Mp4ParseError", err)
	}
}

func testAudioTrak() []byte {
	hdlr := testBox("hdlr", []byte{0, 0, 0, 0}, make([]byte, 4), []byte("soun"), make([]byte, 13))
	mdhd := testBox("mdhd", make([]byte, 12), []byte{0, 0, 0, 1}, []byte{0, 0, 0, 1})
	return testBox("trak", testBox("mdia", mdhd, hdlr))
}

func TestMp4MalformedLaterTrakFailsParse(t *testing.T) {
	// A trak whose child declares more bytes than the trak holds.
	badTrak := testBox("trak", []byte{0, 0, 1, 0, 'm', 'd', 'i', 'a'})
	file := bytes.Join([][]byte{testFtyp(), testBox("moov", testAudioTrak(), badTrak)}, nil)

	po := meta.NewParseOptions()
	po.ParsingMode = meta.ParsingModeStrict
	if _, err := Mp4FileReadFrom(bytes.NewReader(file), po); err == nil {
		t.Fatal("expected the malformed second trak to fail the parse")
	}

	good := bytes.Join([][]byte{testFtyp(), testBox("moov", testAudioTrak())}, nil)
	if _, err := Mp4FileReadFrom(bytes.NewReader(good), po); err != nil {
		t.Fatalf("well-formed file: %v", err)
	}
}

func TestMp4WriteNonFtypIsUnknownFormat(t *testing.T) {
	mem := &memFileLike{buf: testBox("free", make([]byte, 16))}
	ilst := NewIlst()
	ilst.SetTitle("t")
	err := mp4WriteIlstDataInner(mem, ilst, meta.NewWriteOptions())
	var fpe *meta.FileParseError
	if !errors.As(err, &fpe) || !fpe.IsUnknownFormat() {
		t.Fatalf("err = %v, want unknown format", err)
	}
}

func TestMp4WriteMissingMoov(t *testing.T) {
	mem := &memFileLike{buf: testFtyp()}
	ilst := NewIlst()
	ilst.SetTitle("t")
	err := mp4WriteIlstDataInner(mem, ilst, meta.NewWriteOptions())
	var mpe *Mp4ParseError
	if !errors.As(err, &mpe) || mpe.Message != `file does not contain a "moov" atom` {
		t.Fatalf("err = %v, want missing moov Mp4ParseError", err)
	}
}

func TestMp4WriteUsesFirstMoov(t *testing.T) {
	ftyp := testFtyp()
	mem := &memFileLike{buf: bytes.Join([][]byte{ftyp, testBox("moov"), testBox("moov")}, nil)}
	ilst := NewIlst()
	ilst.SetTitle("t")
	if err := mp4WriteIlstDataInner(mem, ilst, meta.NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	moov1 := mem.buf[len(ftyp):]
	first := binary.BigEndian.Uint32(moov1)
	if first <= 8 {
		t.Fatalf("first moov was not extended (size %d)", first)
	}
	if second := binary.BigEndian.Uint32(moov1[first:]); second != 8 || string(moov1[first+4:first+8]) != "moov" {
		t.Fatalf("second moov modified (size %d)", second)
	}
}

func TestMp4WriteLargeFile(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates >16 MiB")
	}
	// Larger than util.TryByteSlice's allocation limit.
	mdat := testBox("mdat", make([]byte, 17<<20))
	buf := bytes.Join([][]byte{testFtyp(), testBox("moov"), mdat}, nil)
	mem := &memFileLike{buf: buf}
	ilst := NewIlst()
	ilst.SetTitle("big")
	if err := mp4WriteIlstData(mem, ilst, meta.NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if len(mem.buf) <= len(buf) {
		t.Fatal("file was not rewritten with the new tag")
	}
}

func TestFragmentOffsetsFollowMetadataGrowth(t *testing.T) {
	data := append(testBox("ftyp", []byte("isom")), testBox("moov")...)
	for track := uint32(1); track <= 2; track++ {
		payload := make([]byte, 16)
		payload[3] = 1
		binary.BigEndian.PutUint32(payload[4:], track)
		binary.BigEndian.PutUint64(payload[8:], uint64(len(data)))
		data = append(data, testBox("moof", testBox("traf", testBox("tfhd", payload)))...)
	}
	file := meta.NewBytesFile(data)
	tag := &Ilst{}
	tag.SetTitle("new title")
	if err := mp4WriteIlstData(file, tag, meta.NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	out := file.Bytes()
	if len(out) <= len(data) {
		t.Fatal("metadata did not grow")
	}
	start := len(out) - 80 // two 40-byte moof/traf/tfhd fragments
	for track := uint32(1); track <= 2; track++ {
		payload := out[start+24:]
		if binary.BigEndian.Uint32(payload[4:]) != track || binary.BigEndian.Uint64(payload[8:]) != uint64(start) {
			t.Fatalf("bad tfhd at %d: %x", start, payload[:16])
		}
		start += 40
	}
}

func TestMp4aChannelConfigurationSeven(t *testing.T) {
	// AAC LC, 44.1 kHz, 7.1 surround in AudioSpecificConfig.
	esds := testBox("esds", make([]byte, 4), []byte{3, 22, 0, 1, 0, 4, 17, 0x40}, make([]byte, 12), []byte{5, 2, 0x12, 0x38})
	var p Mp4Properties
	if err := mp4aProperties(bytes.NewReader(esds), meta.ParsingModeStrict, &p); err != nil {
		t.Fatal(err)
	}
	if p.Channels.OrZero() != 8 {
		t.Fatal(p.Channels)
	}
}

func TestFragmentRandomAccessIndex(t *testing.T) {
	for _, version := range []byte{0, 1} {
		data := append(testBox("ftyp", []byte("isom")), testBox("moov")...)
		start := len(data)
		data = append(data, testBox("moof", testBox("traf"))...)
		width := 4 + 4*int(version)
		payload := make([]byte, 16)
		payload[0], payload[7], payload[11], payload[15] = version, 1, 0x1f, 2
		for range 2 {
			payload = append(payload, make([]byte, 2*width)...)
			payload[len(payload)-1] = byte(start)
			payload = append(payload, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1)
		}
		data = append(data, testBox("mfra", testBox("tfra", payload))...)
		file := meta.NewBytesFile(data)
		tag := &Ilst{}
		tag.SetTitle("title")
		if err := mp4WriteIlstData(file, tag, meta.NewWriteOptions()); err != nil {
			t.Fatal(err)
		}
		out := file.Bytes()
		want := bytes.Index(out, []byte("moof")) - 4
		pos := bytes.Index(out, []byte("tfra")) + 20 + width
		for range 2 {
			if got := binary.BigEndian.Uint32(out[pos+width-4:]); int(got) != want {
				t.Fatalf("v%d offset %d, want %d", version, got, want)
			}
			pos += 2*width + 10
		}
	}
}

func TestOffsetOverflowLeavesOriginalIntact(t *testing.T) {
	for _, name := range []string{"stco", "co64"} {
		payload := []byte{0, 0, 0, 0, 0, 0, 0, 1, 255, 255, 255, 255}
		if name == "co64" {
			payload = append(payload, 255, 255, 255, 255)
		}
		data := append(testBox("ftyp", []byte("isom")), testBox("moov", testBox("trak", testBox("mdia", testBox("minf", testBox("stbl", testBox(name, payload))))))...)
		file := meta.NewBytesFile(bytes.Clone(data))
		tag := &Ilst{}
		tag.SetTitle("grow")
		var overflow *meta.TooMuchDataError
		if err := mp4WriteIlstData(file, tag, meta.NewWriteOptions()); !errors.As(err, &overflow) || !bytes.Equal(file.Bytes(), data) {
			t.Fatalf("%s overflow: %v", name, err)
		}
	}
}

func TestFragmentDurationUsesAudioTrackDefaultsAndOverrides(t *testing.T) {
	words := func(values ...uint32) []byte {
		var out []byte
		for _, v := range values {
			out = binary.BigEndian.AppendUint32(out, v)
		}
		return out
	}
	mdia := testBox("mdia", testBox("mdhd", words(0, 0, 0, 1000, 0)), testBox("hdlr", words(0, 0), []byte("soun")))
	trak := testBox("trak", testBox("tkhd", words(0, 0, 0, 7)), mdia)
	mvex := testBox("mvex", testBox("trex", words(0, 7, 1, 10, 0, 0)))
	movie := testBox("moov", trak, mvex)
	other := testBox("traf", testBox("tfhd", words(8, 2, 500)), testBox("trun", words(0, 20)))
	first := testBox("traf", testBox("tfhd", words(0, 7)), testBox("trun", words(0, 2)))
	second := testBox("traf", testBox("tfhd", words(11, 7, 0, 0, 1, 15)), testBox("trun", words(0, 3)), testBox("trun", words(0x305, 2, 100, 0, 30, 300, 35, 400)))
	data := bytes.Join([][]byte{testFtyp(), movie, testBox("moof", other, first), testBox("moof", second)}, nil)
	f, err := Mp4FileReadFrom(bytes.NewReader(data), meta.NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Properties.Duration.Milliseconds(); got != 130 {
		t.Fatalf("duration %d ms, want 2*10 + 3*15 + 30 + 35", got)
	}
}

func TestAudioSpecificConfigBitAlignment(t *testing.T) {
	for _, tc := range []struct {
		config   []byte
		object   AudioObjectType
		rate     uint32
		channels uint8
	}{
		{[]byte{0x17, 0x80, 0x18, 0x1c, 0x90}, 2, 12345, 2},
		{[]byte{0xf9, 0x48, 0x40}, 42, 44100, 2},
		{[]byte{0xf9, 0x5e, 0x00, 0x60, 0x72, 0xe0}, 42, 12345, 8},
	} {
		n := byte(len(tc.config))
		esds := testBox("esds", make([]byte, 4), []byte{3, 20 + n, 0, 1, 0, 4, 15 + n, 0x40}, make([]byte, 12), []byte{5, n}, tc.config)
		var p Mp4Properties
		if err := mp4aProperties(bytes.NewReader(esds), meta.ParsingModeStrict, &p); err != nil {
			t.Errorf("%x: %v", tc.config, err)
			continue
		}
		if p.SampleRate.OrZero() != tc.rate || p.Channels.OrZero() != tc.channels || p.ExtendedAudioObjectType.OrZero() != tc.object {
			t.Errorf("%x: got type %d rate %d channels %d", tc.config, p.ExtendedAudioObjectType.OrZero(), p.SampleRate.OrZero(), p.Channels.OrZero())
		}
	}
}

func TestDecoderConfigBoundsAndESFlags(t *testing.T) {
	// DependsOn_ES_ID, URL and OCR_ES_ID all precede DecoderConfigDescriptor.
	optional := []byte{0, 1, 3, 'u', 'r', 'l', 0, 2}
	for _, tc := range []struct {
		size  byte
		valid bool
	}{{2, true}, {1, false}} {
		esds := testBox("esds", make([]byte, 4), []byte{3, 30, 0, 1, 0xe0}, optional, []byte{4, 17, 0x40}, make([]byte, 12), []byte{5, tc.size, 0x12, 0x10})
		var p Mp4Properties
		err := mp4aProperties(bytes.NewReader(esds), meta.ParsingModeStrict, &p)
		if tc.valid {
			if err != nil || p.SampleRate.OrZero() != 44100 || p.Channels.OrZero() != 2 {
				t.Errorf("ES flags skipped incorrectly: %+v, %v", p, err)
			}
		} else if err == nil {
			t.Error("read beyond the decoder-specific descriptor")
		}
	}
}
