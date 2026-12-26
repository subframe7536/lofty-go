package lofty_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"

	. "github.com/subframe7536/lofty-go"
)

func TestRejectUnsafeMetadataReplacement(t *testing.T) {
	for _, name := range []string{"full_test.dsf", "full_test.ogg", "full_test.opus", "full_test.spx"} {
		t.Run(name, func(t *testing.T) {
			data := readAsset(t, name)
			kind := TagTypeVorbisComments
			if name == "full_test.dsf" {
				kind = TagTypeID3v2
				binary.LittleEndian.PutUint64(data[20:], 92)
			} else {
				// A partial page following otherwise readable audio is not a clean EOF.
				data = append(data, "OggS"...)
			}
			file := NewBytesFile(bytes.Clone(data))
			tag := NewTag(kind)
			tag.SetTitle("changed")
			if err := tag.SaveTo(file, NewWriteOptions()); err == nil {
				t.Fatal("unsafe replacement succeeded")
			}
			if !bytes.Equal(data, file.Bytes()) {
				t.Fatal("failed write modified the file")
			}
		})
	}
}

func TestMusepackSV5ProbeAndSave(t *testing.T) {
	data := readAsset(t, "mpc_sv5.mpc")
	f, err := ReadFrom(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if f.FileType() != FileTypeMpc {
		t.Fatal(f.FileType())
	}
	m, err := MusepackFileReadFrom(bytes.NewReader(data), NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	tag, ok := m.Ape.Get()
	if !ok {
		t.Fatal("missing APE tag")
	}
	tag.SetTitle("edited")
	file := NewBytesFile(data)
	if err := m.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadFrom(bytes.NewReader(file.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if title, _ := saved.PrimaryTag().Title(); title != "edited" {
		t.Fatal(title)
	}
	for _, kind := range []TagType{TagTypeID3v1, TagTypeID3v2} {
		if saved.Tag(kind) == nil {
			t.Fatalf("lost %v", kind)
		}
	}
}

func TestFlacNativeSavePreservesID3(t *testing.T) {
	data, err := os.ReadFile(testAsset("flac_with_id3v2.flac"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := FlacFileReadFrom(bytes.NewReader(data), NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	vc := NewVorbisCommentsTag()
	vc.SetTitle("edited")
	f.VorbisComments = Some(vc)
	file := NewBytesFile(bytes.Clone(data))
	if err := f.SaveFile(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	n := bytes.Index(data, []byte("fLaC"))
	if n <= 0 || !bytes.HasPrefix(file.Bytes(), data[:n]) {
		t.Fatal("ID3 prefix changed")
	}
	saved, err := ReadFrom(bytes.NewReader(file.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if title, _ := saved.PrimaryTag().Title(); title != "edited" {
		t.Fatal(title)
	}
}

func TestADTSChannelConfigurationSeven(t *testing.T) {
	frame := make([]byte, 100)
	copy(frame, []byte{0xff, 0xf1, 0x51, 0xc0, 12, 0x9f, 0xfc})
	f, err := AacFileReadFrom(bytes.NewReader(bytes.Repeat(frame, 3)), NewParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if f.Properties.Channels != 8 {
		t.Fatalf("channels = %d", f.Properties.Channels)
	}
}

func TestID3MarkerInsideAudioSurvivesSave(t *testing.T) {
	for _, header := range [][]byte{{0xff, 0xfb, 0x90, 0x64}, {0xff, 0xf1, 0x50, 0x80, 12, 0x9f, 0xfc}} {
		audio := make([]byte, 500)
		copy(audio, header)
		copy(audio[50:], "ID3\x04\x00\x00\x00\x00\x00\x00")
		file := NewBytesFile(bytes.Clone(audio))
		tag := NewTag(TagTypeID3v2)
		tag.SetTitle("first")
		if err := tag.SaveTo(file, NewWriteOptions()); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(file.Bytes(), audio) {
			t.Fatalf("lost audio for %x", header)
		}
	}
}

func TestPrimaryTagGrowThenShrink(t *testing.T) {
	for _, name := range []string{
		"full_test.aac", "untagged.aac", "full_test.aiff", "full_test.ape", "full_test.dff", "full_test.dsf",
		"full_test.flac", "full_test.mp1", "full_test.mp2", "full_test.mp3", "full_test.ogg", "full_test.opus",
		"full_test.spx", "full_test.wv", "m4a_codec_aac.m4a", "m4a_codec_alac.m4a", "mp4_codec_als.mp4",
		"mp4_codec_flac.mp4", "mpc_sv5.mpc", "mpc_sv7.mpc", "mpc_sv8.mpc", "wav_format_pcm.wav",
	} {
		t.Run(name, func(t *testing.T) {
			raw := readAsset(t, name)
			file := NewBytesFile(bytes.Clone(raw))
			f, err := ReadFrom(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			kind := f.FileType()
			var prefix []byte
			if kind == FileTypeMpc {
				// These fixtures have a trailing APEv2 header after the audio.
				i := bytes.Index(raw, []byte("APETAGEX"))
				if i <= 0 {
					t.Fatal("missing APEv2 header")
				}
				prefix = raw[:i]
			}
			for _, title := range []string{strings.Repeat("长", 5000), "short"} {
				tag := f.PrimaryTagMutOrInsert()
				tag.SetTitle(title)
				if err := tag.SaveTo(file, NewWriteOptions()); err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(file.Bytes(), prefix) {
					t.Fatal("modified audio before the APEv2 tag")
				}
				f, err = ReadFrom(bytes.NewReader(file.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				if f.FileType() != kind || f.PrimaryTag() == nil {
					t.Fatal("lost format or primary tag")
				}
				if got, ok := f.PrimaryTag().Title(); !ok || got != title {
					t.Fatalf("title length %d, want %d", len(got), len(title))
				}
			}
		})
	}
}

func TestProbePastID3Footer(t *testing.T) {
	var b bytes.Buffer
	tag := NewId3v2Tag()
	tag.SetFlags(Id3v2TagFlags{Footer: true})
	tag.SetTitle("prefixed")
	if err := tag.DumpTo(&b, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Bytes(), []byte("3DI")) {
		t.Fatal("missing footer")
	}
	for name, kind := range map[string]FileType{"full_test.flac": FileTypeFlac, "mpc_sv8.mpc": FileTypeMpc, "full_test.ape": FileTypeApe} {
		data := append(bytes.Clone(b.Bytes()), readAsset(t, name)...)
		p, err := NewProbe(bytes.NewReader(data)).GuessFileType()
		if err != nil {
			t.Fatal(err)
		}
		if got := p.FileType().OrZero(); got != kind {
			t.Errorf("%s: detected %v", name, got)
		}
	}
}

func TestReplaceConsecutiveID3Tags(t *testing.T) {
	raw := readAsset(t, "untagged.aac")
	var b bytes.Buffer
	for _, name := range []string{"one", strings.Repeat("two", 1000), "three"} {
		tag := NewId3v2Tag()
		tag.SetFlags(Id3v2TagFlags{Footer: true})
		tag.SetTitle(name)
		if err := tag.DumpTo(&b, NewWriteOptions()); err != nil {
			t.Fatal(err)
		}
	}
	file := NewBytesFile(append(b.Bytes(), raw...))
	tag := NewId3v2Tag()
	tag.SetTitle("new")
	if err := tag.SaveTo(file, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := tag.DumpTo(&want, NewWriteOptions()); err != nil {
		t.Fatal(err)
	}
	want.Write(raw)
	if !bytes.Equal(file.Bytes(), want.Bytes()) {
		t.Fatal("stale ID3 tag or changed audio")
	}
}

func TestMissingID3FooterPreservesAudio(t *testing.T) {
	raw := append([]byte("ID3\x04\x00\x10\x00\x00\x00\x00"), readAsset(t, "untagged.aac")...)
	file := NewBytesFile(bytes.Clone(raw))
	tag := NewTag(TagTypeID3v2)
	tag.SetTitle("new")
	if err := WriteId3v2(file, tag, NewWriteOptions()); err == nil || !bytes.Equal(raw, file.Bytes()) {
		t.Fatal("missing footer consumed audio")
	}
}
