package lofty_test

import (
	"bytes"
	"encoding/binary"
	"os"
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
