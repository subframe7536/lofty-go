package iff_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	. "github.com/subframe7536/lofty-go"
	"github.com/subframe7536/lofty-go/id3v2"
	"github.com/subframe7536/lofty-go/iff"
	"github.com/subframe7536/lofty-go/internal/testutil"
)

func dffTempFile(t *testing.T, relPath string) FileLike {
	t.Helper()
	f := testutil.TempFile(t, testutil.Path("lofty-rs", "lofty", relPath))
	return NewOSFile(f)
}

func TestDffProbeAndRead(t *testing.T) {
	path := testutil.Path("lofty-rs", "lofty", "tests", "files", "assets", "minimal", "full_test.dff")
	probe, err := NewProbeFromPath(path)
	if err != nil {
		t.Fatal(err)
	}
	probe, err = probe.GuessFileType()
	if err != nil {
		t.Fatal(err)
	}
	if ft, ok := probe.FileType().Get(); !ok || !ft.Equal(FileTypeDff) {
		t.Fatalf("guessed FileType = %v, %v; want DFF", ft, ok)
	}

	opts := NewParseOptions()
	opts.ReadProperties = false
	tf, err := probe.Options(opts).Read()
	if err != nil {
		t.Fatal(err)
	}
	if !tf.FileType().Equal(FileTypeDff) {
		t.Fatalf("FileType = %v, want DFF", tf.FileType())
	}

	id3Tag := tf.Tag(TagTypeID3v2)
	if id3Tag == nil {
		t.Fatal("missing ID3v2 tag")
	}
	if a, ok := id3Tag.Artist(); !ok || a != "Foo artist" {
		t.Fatalf("ID3v2 artist = %q, %v; want Foo artist", a, ok)
	}

	dffTag := tf.Tag(TagTypeDffText)
	if dffTag == nil {
		t.Fatal("missing DffText tag")
	}
	if a, ok := dffTag.Artist(); !ok || a != "Bar artist" {
		t.Fatalf("DffText artist = %q, %v; want Bar artist", a, ok)
	}
}

func TestDffWriteAndRemove(t *testing.T) {
	rel := "tests/files/assets/minimal/full_test.dff"
	file := dffTempFile(t, rel)

	opts := NewParseOptions()
	opts.ReadProperties = false
	probe, err := NewProbe(file).Options(opts).GuessFileType()
	if err != nil {
		t.Fatal(err)
	}
	tf, err := probe.Read()
	if err != nil {
		t.Fatal(err)
	}

	// Update ID3v2 artist
	id3Tag := tf.Tag(TagTypeID3v2)
	if a, _ := id3Tag.Artist(); a != "Foo artist" {
		t.Fatalf("initial ID3v2 artist = %q", a)
	}
	id3Tag.SetArtist("Bar artist")
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := id3Tag.SaveTo(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}

	// Update DFF text artist
	dffTag := tf.Tag(TagTypeDffText)
	if a, _ := dffTag.Artist(); a != "Bar artist" {
		t.Fatalf("initial DffText artist = %q", a)
	}
	dffTag.SetArtist("Baz artist")
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := dffTag.SaveTo(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}

	// Reread and verify
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	probe, err = NewProbe(file).Options(opts).GuessFileType()
	if err != nil {
		t.Fatal(err)
	}
	tf2, err := probe.Read()
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := tf2.Tag(TagTypeID3v2).Artist(); a != "Bar artist" {
		t.Fatalf("reread ID3v2 artist = %q, want Bar artist", a)
	}
	if a, _ := tf2.Tag(TagTypeDffText).Artist(); a != "Baz artist" {
		t.Fatalf("reread DffText artist = %q, want Baz artist", a)
	}

	// Remove ID3v2
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := TagTypeID3v2.RemoveFrom(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f, err := iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.ID3v2.IsSome() {
		t.Fatal("expected ID3v2 to be removed")
	}
	if f.TextChunks.IsNone() {
		t.Fatal("expected DffText to remain")
	}

	// Remove DffText
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := TagTypeDffText.RemoveFrom(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f, err = iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.TextChunks.IsSome() {
		t.Fatal("expected DffText to be removed")
	}
}

func TestDsdiffProperties(t *testing.T) {
	data, err := os.ReadFile(testutil.Path("lofty-rs", "lofty", "tests", "taglib", "data", "empty10ms.dff"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := iff.DffFileReadFrom(bytes.NewReader(data), NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	p := f.Properties
	if p.Duration != 10*time.Millisecond {
		t.Fatalf("duration = %v, want 10ms", p.Duration)
	}
	if p.AudioBitrate != 5644 {
		t.Fatalf("audio bitrate = %d, want 5644", p.AudioBitrate)
	}
	if p.Channels != 2 {
		t.Fatalf("channels = %d, want 2", p.Channels)
	}
	if p.SampleRate != 2_822_400 {
		t.Fatalf("sample rate = %d, want 2822400", p.SampleRate)
	}
	if p.SampleCount != 28224 {
		t.Fatalf("sample count = %d, want 28224", p.SampleCount)
	}
}

func TestDsdiffSaveId3v2AndId3v23(t *testing.T) {
	rel := "tests/taglib/data/empty10ms.dff"

	// test_save_id3v2
	file := dffTempFile(t, rel)
	f, err := iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.ID3v2.IsSome() {
		t.Fatal("expected no initial ID3v2")
	}
	tag := id3v2.NewId3v2Tag()
	tag.SetTitle("TitleXXX")
	f.ID3v2 = Some(tag)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f, err = iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	id3t, ok := f.ID3v2.Get()
	if !ok {
		t.Fatal("expected ID3v2 after save")
	}
	if title := id3t.Title(); title != "TitleXXX" {
		t.Fatalf("title = %q, want TitleXXX", title)
	}
	id3t.RemoveTitle()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f, err = iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.ID3v2.IsSome() {
		t.Fatal("expected ID3v2 to be stripped when empty")
	}

	// test_save_id3v23
	file2 := dffTempFile(t, rel)
	xxx := strings.Repeat("X", 254)
	f2, err := iff.DffFileReadFrom(file2, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	tag2 := id3v2.NewId3v2Tag()
	tag2.SetTitle(xxx)
	tag2.SetArtist("Artist A")
	f2.ID3v2 = Some(tag2)
	wo := NewWriteOptions()
	wo.UseID3v23 = true
	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f2.SaveFile(file2, wo); err != nil {
		t.Fatal(err)
	}
	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f2, err = iff.DffFileReadFrom(file2, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	id3v3, _ := f2.ID3v2.Get()
	if id3v3.OriginalVersion() != Id3v2Version3 {
		t.Fatalf("version = %v, want V3", id3v3.OriginalVersion())
	}
	if a := id3v3.Artist(); a != "Artist A" {
		t.Fatalf("artist = %q, want Artist A", a)
	}
	if ti := id3v3.Title(); ti != xxx {
		t.Fatalf("title len = %d, want 254", len(ti))
	}
}

func TestDsdiffRepeatedSaveAndDiin(t *testing.T) {
	rel := "tests/taglib/data/empty10ms.dff"

	// test_repeated_save
	file := dffTempFile(t, rel)
	if n, err := file.Len(); err != nil || n != 7186 {
		t.Fatalf("initial len = %d, %v; want 7186", n, err)
	}
	f, err := iff.DffFileReadFrom(file, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	tag := id3v2.NewId3v2Tag()
	tag.SetTitle("NEW TITLE")
	f.ID3v2 = Some(tag)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	tag.SetTitle("NEW TITLE 2")
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if n, err := file.Len(); err != nil || n != 8254 {
		t.Fatalf("len after 2nd save = %d, %v; want 8254", n, err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if n, err := file.Len(); err != nil || n != 8254 {
		t.Fatalf("len after 3rd save = %d, %v; want 8254", n, err)
	}

	// test_save_diin + comments round-trip
	file2 := dffTempFile(t, rel)
	f2, err := iff.DffFileReadFrom(file2, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	tc := iff.NewDffTextTag()
	tc.SetArtist("DIIN Artist")
	tc.SetTitle("DIIN Title")
	tc.Comments = []iff.DffComment{
		{
			Timestamp: Timestamp{Year: 2026, Month: Some[uint8](12), Day: Some[uint8](5), Hour: Some[uint8](10), Minute: Some[uint8](30)},
			Type:      iff.DffCommentGeneral(),
			Text:      "Odd",
		},
		{
			Timestamp: Timestamp{Year: 2026, Month: Some[uint8](12), Day: Some[uint8](5), Hour: Some[uint8](11), Minute: Some[uint8](0)},
			Type:      iff.DffCommentSoundSource(iff.SoundSourceDsdRecording),
			Text:      "Even",
		},
	}
	f2.TextChunks = Some(tc)
	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f2.SaveFile(file2, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}

	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f2, err = iff.DffFileReadFrom(file2, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := f2.TextChunks.Get()
	if a, _ := got.Artist(); a != "DIIN Artist" {
		t.Fatalf("artist = %q", a)
	}
	if ti, _ := got.Title(); ti != "DIIN Title" {
		t.Fatalf("title = %q", ti)
	}
	if len(got.Comments) != 2 || got.Comments[0].Text != "Odd" || got.Comments[1].Text != "Even" {
		t.Fatalf("comments = %+v", got.Comments)
	}
	if got.Len() != 4 {
		t.Fatalf("len = %d, want 4", got.Len())
	}

	// Clear and verify removal
	got.Clear()
	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := f2.SaveFile(file2, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if _, err := file2.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	f2, err = iff.DffFileReadFrom(file2, NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f2.TextChunks.IsSome() {
		t.Fatal("expected TextChunks to be removed after Clear+Save")
	}
}

func TestDffChannelMask(t *testing.T) {
	if v, ok := ChannelMaskFromDffLoudspeakerConfig(0).Get(); !ok || v != ChannelMaskStereo {
		t.Fatalf("config 0 = %v, %v, want Stereo", v, ok)
	}
	if v, ok := ChannelMaskFromDffLoudspeakerConfig(3).Get(); !ok || v != (ChannelMaskLinearSurround|ChannelMaskBackLeft|ChannelMaskBackRight) {
		t.Fatalf("config 3 = %v, %v", v, ok)
	}
	if v, ok := ChannelMaskFromDffLoudspeakerConfig(4).Get(); !ok || v != (ChannelMaskLinearSurround|ChannelMaskLowFrequency|ChannelMaskBackLeft|ChannelMaskBackRight) {
		t.Fatalf("config 4 = %v, %v", v, ok)
	}
	if got := ChannelMaskFromDffLoudspeakerConfig(1); got.IsSome() {
		t.Fatalf("config 1 = %v, want None", got)
	}
}
