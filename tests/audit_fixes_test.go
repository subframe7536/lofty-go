package lofty_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"

	. "github.com/subframe7536/lofty-go"
	"github.com/subframe7536/lofty-go/id3v2"
	"github.com/subframe7536/lofty-go/iff"
	"github.com/subframe7536/lofty-go/lyrics3"
	"github.com/subframe7536/lofty-go/mp4"
)

func TestAuditCoreAndMetaFixes(t *testing.T) {
	// Tag.SetPicture with negative index appends instead of panicking.
	tag := NewTag(TagTypeID3v2)
	pic := PictureUnchecked([]byte{1, 2, 3}).PicType(PictureTypeCoverFront).MimeType(MimeTypePng).Build()
	tag.SetPicture(-1, pic)
	if len(tag.Pictures()) != 1 {
		t.Fatalf("SetPicture(-1): len = %d, want 1", len(tag.Pictures()))
	}

	// Zero FileType string is UNKNOWN, not CUSTOM:.
	var zeroFT FileType
	if got := zeroFT.String(); got != "UNKNOWN" {
		t.Fatalf("FileType{}.String() = %q, want UNKNOWN", got)
	}

	// TimestampParseError with nil Source does not panic.
	tpe := &TimestampParseError{Kind: TimestampParseErrorIo}
	if msg := tpe.Error(); msg == "" {
		t.Fatal("TimestampParseError{Io, nil}.Error() returned empty string")
	}
	tpeField := &TimestampParseError{Kind: TimestampParseErrorFieldTooLarge, Field: TimestampFieldYear}
	if got := tpeField.Error(); got != "field 'Year' exceeds its limits" {
		t.Fatalf("TimestampParseError field msg = %q", got)
	}

	// BytesFile.Write(nil) past EOF must not grow buffer.
	bf := NewBytesFile([]byte{1, 2, 3})
	if _, err := bf.Seek(100, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if n, err := bf.Write(nil); err != nil || n != 0 {
		t.Fatalf("Write(nil) = (%d, %v), want (0, nil)", n, err)
	}
	if len(bf.Bytes()) != 3 {
		t.Fatalf("BytesFile grew to %d on empty write", len(bf.Bytes()))
	}

	// DecodeText rejects invalid encoding.
	if _, err := DecodeText(bytes.NewReader([]byte("abc")), TextDecodeOptions{Encoding: TextEncoding(99)}); err == nil {
		t.Fatal("DecodeText with invalid encoding succeeded, want error")
	}

	// SetCustomRatingProvider(nil) returns false; MusicBeeProvider handles invalid StarRating.
	if SetCustomRatingProvider(nil) {
		t.Fatal("SetCustomRatingProvider(nil) returned true")
	}
	if got := (MusicBeeProvider{}).Rate(TagTypeID3v2, StarRating(0)); got != 0 {
		t.Fatalf("MusicBeeProvider.Rate(ID3v2, 0) = %d, want 0", got)
	}
}

func TestAuditId3v2CompanionAndRemoveKey(t *testing.T) {
	// Companion-only ID3v2 tag (tag.IsEmpty() == true) must still serialize on DumpTo.
	v2 := id3v2.NewId3v2Tag()
	v2.Frames.Insert(id3v2.NewPrivateFrame("com.example.test", []byte{0xDE, 0xAD}))
	generic := v2.Tag()
	if !generic.IsEmpty() {
		t.Fatalf("expected generic tag with only PRIV frame to have IsEmpty() == true")
	}
	var dumped bytes.Buffer
	if err := generic.DumpTo(&dumped, NewWriteOptions()); err != nil {
		t.Fatalf("DumpTo failed: %v", err)
	}
	if dumped.Len() == 0 {
		t.Fatal("DumpTo wrote 0 bytes for companion-only ID3v2 tag")
	}

	// Id3v2TagFromTag must not clear or mutate input's CompanionTag.
	_ = id3v2.Id3v2TagFromTag(generic)
	if generic.CompanionTag() == nil {
		t.Fatal("Id3v2TagFromTag cleared input CompanionTag")
	}

	// Id3v2Tag.RemoveKey must remove TXXX, UFID, TIPL, and ParentalAdvisory frames.
	v2b := id3v2.NewId3v2Tag()
	v2b.Frames.Insert(id3v2.NewExtendedTextFrame(TextEncodingUTF8, "REPLAYGAIN_ALBUM_GAIN", "-5.0 dB"))
	v2b.Frames.Insert(id3v2.NewExtendedTextFrame(TextEncodingUTF8, "ITUNESADVISORY", "1"))
	v2b.Frames.Insert(id3v2.NewUniqueFileIdentifierFrame("http://musicbrainz.org", []byte("abc-123")))
	v2b.Frames.Insert(id3v2.NewKeyValueFrame(id3v2.FrameIdValid("TIPL"), TextEncodingUTF8, [][2]string{{"producer", "Alice"}, {"engineer", "Bob"}}))

	v2b.RemoveKey(ItemKeyReplayGainAlbumGain)
	v2b.RemoveKey(ItemKeyParentalAdvisory)
	v2b.RemoveKey(ItemKeyMusicBrainzRecordingId)
	v2b.RemoveKey(ItemKeyProducer)

	if len(v2b.Frames.Frames()) != 1 {
		t.Fatalf("remaining frames = %d, want 1 (TIPL with engineer)", len(v2b.Frames.Frames()))
	}
	kv, ok := v2b.Frames.Frames()[0].(*id3v2.KeyValueFrame)
	if !ok || len(kv.KeyValuePairs) != 1 || kv.KeyValuePairs[0][0] != "engineer" {
		t.Fatalf("unexpected remaining TIPL pairs: %+v", kv)
	}
}

func TestAuditLyrics3NonDestructiveAndEmptyStrip(t *testing.T) {
	tag := NewTag(TagTypeLyrics3v2)
	tag.SetTitle("Hello")
	tag.InsertText(ItemKeyLyrics, "La la la")

	l1 := lyrics3.Lyrics3v2TagFromTag(tag)
	l2 := lyrics3.Lyrics3v2TagFromTag(tag)
	if v, ok := l1.ExtendedTrackTitle.Get(); !ok || v != "Hello" {
		t.Fatalf("first conversion title = (%q, %v)", v, ok)
	}
	if v, ok := l2.ExtendedTrackTitle.Get(); !ok || v != "Hello" {
		t.Fatalf("second conversion title = (%q, %v) — input tag was mutated", v, ok)
	}

	// Lyrics3v2 tag with only Some("") should encode to empty (strip).
	emptyL := &lyrics3.Lyrics3v2Tag{Lyrics: Some("")}
	var buf bytes.Buffer
	if err := emptyL.DumpTo(&buf, NewWriteOptions()); err != nil {
		t.Fatalf("DumpTo failed: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("DumpTo for Some(\"\") wrote %d bytes, want 0", buf.Len())
	}
}

func TestAuditMp4IlstLocatorIgnored(t *testing.T) {
	tag := NewTag(TagTypeMp4Ilst)
	tag.Push(NewTagItem(ItemKeyTrackTitle, ItemValueLocator("https://example.com")))
	ilst := mp4.IlstFromTag(tag)
	if !ilst.IsEmpty() {
		t.Fatalf("IlstFromTag accepted ItemValueLocator, got %d atoms", ilst.Len())
	}
}

func TestAuditFlacReadOnlyId3v2Rejected(t *testing.T) {
	v2 := id3v2.NewId3v2Tag()
	v2.SetTitle("Nope")

	bf := NewBytesFile([]byte("fLaC"))
	err := v2.SaveTo(bf, NewWriteOptions())
	var unsupported *UnsupportedTagError
	if !errors.As(err, &unsupported) {
		t.Fatalf("SaveTo with non-empty ID3v2 err = %v, want UnsupportedTagError", err)
	}
}

func TestAuditMpegConflictingLyrics3(t *testing.T) {
	f := &MpegFile{
		Lyrics3:   Some(&lyrics3.Lyrics3Tag{Lyrics: "v1"}),
		Lyrics3v2: Some(&lyrics3.Lyrics3v2Tag{Lyrics: Some("v2")}),
	}
	bf := NewBytesFile(nil)
	err := f.SaveFile(bf, NewWriteOptions())
	var conflict *ConflictingTagError
	if !errors.As(err, &conflict) {
		t.Fatalf("MpegFile.SaveFile with Lyrics3+Lyrics3v2 err = %v, want ConflictingTagError", err)
	}
}

func TestAuditIffSaveFilePreservesFormatSpecific(t *testing.T) {
	// AIFF COMT preserved by AiffFile.SaveFile.
	var aiffBuf bytes.Buffer
	aiffBuf.WriteString("FORM")
	aiffBuf.Write([]byte{0, 0, 0, 30}) // size = 4 ("AIFF") + 8 ("COMM"+size) + 18
	aiffBuf.WriteString("AIFF")
	aiffBuf.WriteString("COMM")
	aiffBuf.Write([]byte{0, 0, 0, 18})
	aiffBuf.Write(make([]byte, 18))
	bf := NewBytesFile(aiffBuf.Bytes())

	af := &AiffFile{
		TextChunks: Some(&iff.AiffTextTag{
			Name:     Some("Title"),
			Comments: []iff.AiffComment{{Timestamp: 1, MarkerID: 2, Text: "kept comment"}},
		}),
	}
	if err := af.SaveFile(bf, NewWriteOptions()); err != nil {
		t.Fatalf("AiffFile.SaveFile failed: %v (unwrap: %v)", err, errors.Unwrap(err))
	}
	if !bytes.Contains(bf.Bytes(), []byte("kept comment")) {
		t.Fatal("AiffFile.SaveFile dropped COMT comment")
	}
}

func TestCompanionOnlyID3Save(t *testing.T) {
	for _, name := range []string{"wav_format_pcm.wav", "full_test.aiff", "full_test.dff", "full_test.dsf", "full_test.mp3", "full_test.aac"} {
		t.Run(name, func(t *testing.T) {
			f := NewBytesFile(readAsset(t, name))
			opts := NewWriteOptions()
			tag := NewId3v2Tag()
			id := FrameIdValid("XABC")
			data := []byte{1, 2, 3}
			tag.Frames.Push(NewBinaryFrame(id, data))
			if err := tag.SaveTo(f, opts); err != nil {
				t.Fatal(err)
			}
			read := func() *TaggedFile {
				tf, err := ReadFrom(bytes.NewReader(f.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				return tf
			}
			bound := NewBoundTaggedFile(f, read())
			if err := bound.Save(opts); err != nil {
				t.Fatal(err)
			}
			for _, tf := range []*TaggedFile{read(), &bound.TaggedFile} {
				g := tf.Tag(TagTypeID3v2)
				if g == nil || !g.HasFormatSpecificItems() {
					t.Fatal("lost companion-only ID3 tag")
				}
				frame, ok := Id3v2TagFromTag(g).Frames.Get(id).(*BinaryFrame)
				if !ok || !bytes.Equal(frame.Data, data) {
					t.Fatal("lost binary frame")
				}
			}
			if err := TagTypeID3v2.RemoveFrom(f, opts); err != nil {
				t.Fatal(err)
			}
			if read().Tag(TagTypeID3v2) != nil {
				t.Fatal("explicit removal left ID3 tag")
			}
		})
	}
}

func TestWavWriteBeforeInvalidChunk(t *testing.T) {
	original, err := os.ReadFile(testAsset("issue_174_waveformatextensible-ieeefloat-44100Hz-mono95060.wav"))
	if err != nil {
		t.Fatal(err)
	}
	// The malformed LIST starts at byte 174, inside the declared RIFF size.
	for _, typ := range []TagType{TagTypeID3v2, TagTypeRiffInfo} {
		t.Run(typ.String(), func(t *testing.T) {
			f := NewBytesFile(bytes.Clone(original))
			tag := NewTag(typ)
			tag.SetTitle("title")
			wo := NewWriteOptions()
			wo.ParseOptions.ParsingMode = ParsingModeStrict
			if err := tag.SaveTo(f, wo); err == nil || !bytes.Equal(f.Bytes(), original) {
				t.Fatal("strict write must fail without modifying the file")
			}
			for _, title := range []string{"first", "a longer replacement"} {
				tag.SetTitle(title)
				if err := tag.SaveTo(f, NewWriteOptions()); err != nil {
					t.Fatal(err)
				}
				// Only the RIFF length may change before the insertion point.
				if len(f.Bytes()) < len(original) || !bytes.Equal(f.Bytes()[:4], original[:4]) || !bytes.Equal(f.Bytes()[8:174], original[8:174]) {
					t.Fatal("header or audio changed")
				}
				if !bytes.HasSuffix(f.Bytes(), original[174:]) {
					t.Fatal("malformed tail changed")
				}
				tf, err := ReadFrom(bytes.NewReader(f.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				if tf.Tag(typ) == nil {
					t.Fatal("new tag is unreachable")
				}
				if got, _ := tf.Tag(typ).Title(); got != title {
					t.Fatalf("title = %q, want %q", got, title)
				}
			}
		})
	}
}

func TestCompanionOnlyID3ReadOnly(t *testing.T) {
	tag := NewId3v2Tag()
	tag.Frames.Push(NewBinaryFrame(FrameIdValid("XABC"), []byte{1}))
	for _, name := range []string{"../flac_with_id3v2.flac", "full_test.ape", "mpc_sv8.mpc"} {
		t.Run(name, func(t *testing.T) {
			original := readAsset(t, name)
			f := NewBytesFile(bytes.Clone(original))
			var unsupported *UnsupportedTagError
			if err := tag.Tag().SaveTo(f, NewWriteOptions()); !errors.As(err, &unsupported) || !bytes.Equal(f.Bytes(), original) {
				t.Fatalf("expected read-only rejection without modification, got %v", err)
			}
		})
	}
}

func TestDuplicateIffTags(t *testing.T) {
	wav, err := os.ReadFile(taglibPath("duplicate_tags.wav"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		typ  TagType
		src  []byte
	}{
		{"wav ID3", TagTypeID3v2, wav},
		{"wav INFO", TagTypeRiffInfo, wav},
		{"aiff", TagTypeID3v2, readAsset(t, "full_test.aiff")},
		{"dff", TagTypeID3v2, readAsset(t, "full_test.dff")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewBytesFile(bytes.Clone(tc.src))
			if tc.name == "aiff" || tc.name == "dff" {
				// Append another ID3 chunk to the tagged fixture.
				var buf bytes.Buffer
				old := NewId3v2Tag()
				old.SetTitle("old")
				if err := old.DumpTo(&buf, NewWriteOptions()); err != nil {
					t.Fatal(err)
				}
				b := append(f.Bytes(), "id3 "...)
				if tc.name == "dff" {
					b = binary.BigEndian.AppendUint64(b, uint64(buf.Len()))
				} else {
					b = binary.BigEndian.AppendUint32(b, uint32(buf.Len()))
				}
				b = append(b, buf.Bytes()...)
				if buf.Len()%2 != 0 {
					b = append(b, 0)
				}
				if tc.name == "dff" {
					binary.BigEndian.PutUint64(b[4:], uint64(len(b)-12))
				} else {
					binary.BigEndian.PutUint32(b[4:], uint32(len(b)-8))
				}
				f = NewBytesFile(b)
			}
			read := func() *TaggedFile {
				tf, err := ReadFrom(bytes.NewReader(f.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				return tf
			}
			for _, title := range []string{"first", "a much longer second title", "A"} {
				tf := read()
				tag := tf.Tag(tc.typ)
				if tag == nil {
					t.Fatal("missing tag")
				}
				tag.SetTitle(title)
				if err := tag.SaveTo(f, NewWriteOptions()); err != nil {
					t.Fatal(err)
				}
				got := read().Tag(tc.typ)
				if got == nil {
					t.Fatal("lost tag")
				}
				if titles := got.GetStrings(ItemKeyTrackTitle); len(titles) != 1 || titles[0] != title {
					t.Fatalf("titles %q, want only %q", titles, title)
				}
			}
			if err := tc.typ.RemoveFrom(f, NewWriteOptions()); err != nil {
				t.Fatal(err)
			}
			if read().Tag(tc.typ) != nil {
				t.Fatal("old tag reappeared")
			}
		})
	}
}
