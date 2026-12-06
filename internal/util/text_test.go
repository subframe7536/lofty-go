package util

import (
	"bytes"
	"testing"
)

// Ported from util/text.rs tests

const textTestString = "l\u00f8ft\u00a5"

func TestTextDecode(t *testing.T) {
	// No BOM
	utf16Decode, err := Utf16DecodeBytes(
		[]byte{0x00, 0x6C, 0x00, 0xF8, 0x00, 0x66, 0x00, 0x74, 0x00, 0xA5, 0x00, 0x00},
		BigEndian,
	)
	if err != nil {
		t.Fatal(err)
	}
	if utf16Decode != textTestString {
		t.Fatalf("got %q", utf16Decode)
	}

	// BOM test
	beDecode, err := DecodeText(
		bytes.NewReader([]byte{0xFE, 0xFF, 0x00, 0x6C, 0x00, 0xF8, 0x00, 0x66, 0x00, 0x74, 0x00, 0xA5, 0x00, 0x00}),
		TextDecodeOptions{Encoding: TextEncodingUTF16},
	)
	if err != nil {
		t.Fatal(err)
	}
	leDecode, err := DecodeText(
		bytes.NewReader([]byte{0xFF, 0xFE, 0x6C, 0x00, 0xF8, 0x00, 0x66, 0x00, 0x74, 0x00, 0xA5, 0x00, 0x00, 0x00}),
		TextDecodeOptions{Encoding: TextEncodingUTF16},
	)
	if err != nil {
		t.Fatal(err)
	}
	if beDecode.Content != leDecode.Content || beDecode.BytesRead != leDecode.BytesRead {
		t.Fatalf("be=%q(%d) le=%q(%d)", beDecode.Content, beDecode.BytesRead, leDecode.Content, leDecode.BytesRead)
	}
	if beDecode.Content != textTestString {
		t.Fatalf("got %q", beDecode.Content)
	}
}

func TestTextEncode(t *testing.T) {
	// No BOM
	utf16EncodeBE := Utf16Encode(textTestString, BigEndian, true, false)
	wantBE := []byte{0xFE, 0xFF, 0x00, 0x6C, 0x00, 0xF8, 0x00, 0x66, 0x00, 0x74, 0x00, 0xA5}
	if !bytes.Equal(utf16EncodeBE, wantBE) {
		t.Fatalf("got %x", utf16EncodeBE)
	}

	// BOM test
	beNoBOM := Utf16Encode(textTestString, BigEndian, false, false)
	if !bytes.Equal(beNoBOM, wantBE[2:]) {
		t.Fatalf("got %x", beNoBOM)
	}
	leEncode := Utf16Encode(textTestString, LittleEndian, true, false)
	wantLE := []byte{0xFF, 0xFE, 0x6C, 0x00, 0xF8, 0x00, 0x66, 0x00, 0x74, 0x00, 0xA5, 0x00}
	if !bytes.Equal(leEncode, wantLE) {
		t.Fatalf("got %x", leEncode)
	}

	utf8Encode, err := TextEncodingUTF8.Encode(textTestString, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(utf8Encode, []byte(textTestString)) {
		t.Fatalf("got %x", utf8Encode)
	}
}

func TestMisalignedUTF16(t *testing.T) {
	// "Hi" with a trailing null byte (odd length)
	text := []byte{0xFE, 0xFF, 0, 'H', 0, 'i', 0, 0, 0}

	res, err := DecodeText(
		bytes.NewReader(text),
		NewTextDecodeOptions().WithParseMode(ParsingModeBestAttempt).WithEncoding(TextEncodingUTF16),
	)
	if err != nil {
		t.Fatalf("BestAttempt DecodeText: %v", err)
	}
	if res.Content != "Hi" || res.BOM != [2]byte{0xFE, 0xFF} {
		t.Fatalf("got content=%q bom=%x, want Hi / feff", res.Content, res.BOM)
	}

	if _, err := DecodeText(
		bytes.NewReader(text),
		NewTextDecodeOptions().WithParseMode(ParsingModeStrict).WithEncoding(TextEncodingUTF16),
	); err == nil {
		t.Fatal("expected error in Strict mode for misaligned UTF-16")
	}
}

func TestTrimsNulls(t *testing.T) {
	cases := []struct {
		enc  TextEncoding
		data []byte
	}{
		{TextEncodingUTF8, []byte("Test\x00\x00\x00\x00")},
		{TextEncodingUTF16, []byte("\xFE\xFF\x00T\x00e\x00s\x00t\x00\x00\x00\x00")},
		{TextEncodingUTF16BE, []byte("\x00T\x00e\x00s\x00t\x00\x00\x00\x00")},
	}
	for _, tc := range cases {
		res, err := DecodeText(
			bytes.NewReader(tc.data),
			NewTextDecodeOptions().WithParseMode(ParsingModeStrict).WithEncoding(tc.enc),
		)
		if err != nil {
			t.Fatalf("enc=%v: %v", tc.enc, err)
		}
		if res.Content != "Test" {
			t.Fatalf("enc=%v: got %q, want Test", tc.enc, res.Content)
		}
	}
}
