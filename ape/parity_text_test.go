package ape

import (
	"errors"
	"testing"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// Rust accessors (`impl_accessor!`, `split_num_pair`) only read
// `ItemValue::Text` items; locators are invisible to them.
func TestApeAccessorsIgnoreLocators(t *testing.T) {
	tag := NewApeTag()
	tag.Push(mustApeItem(t, "Artist", meta.ItemValueLocator("http://example.com")))
	tag.Push(mustApeItem(t, "Track", meta.ItemValueLocator("3/5")))
	if v, ok := tag.Artist(); ok {
		t.Fatalf("Artist() = %q, want none for a locator", v)
	}
	if v, ok := tag.Track(); ok {
		t.Fatalf("Track() = %d, want none for a locator", v)
	}
}

// Rust `split_tag` only splits "N/T" pairs held in text items. A locator
// keeps its `from_key` mapping, which for "Track" is TrackTotal (the later
// APE_MAP insert overwrites TrackNumber in Rust's HashMap).
func TestApeSplitTagLocatorTrackNotSplit(t *testing.T) {
	tag := NewApeTag()
	tag.Push(mustApeItem(t, "Track", meta.ItemValueLocator("3/5")))
	_, generic := tag.SplitTag()
	items := generic.GetItems(meta.ItemKeyTrackTotal)
	if len(items) != 1 || items[0].Value().Kind() != meta.ItemValueKindLocator {
		t.Fatalf("track items = %+v, want one unsplit locator", items)
	}
	if len(generic.GetItems(meta.ItemKeyTrackNumber)) != 0 {
		t.Fatal("locator Track must not be split into a TrackNumber")
	}
}

// Rust `set_number` trims text, accepts a leading '+', and ignores locators.
func TestApeSetNumberParity(t *testing.T) {
	generic := meta.NewTag(meta.TagTypeApe)
	generic.PushUnchecked(meta.NewTagItem(meta.ItemKeyTrackNumber, meta.ItemValueText(" +4 ")))
	generic.PushUnchecked(meta.NewTagItem(meta.ItemKeyDiscNumber, meta.ItemValueLocator("2")))
	ape := ApeTagFromTag(generic)
	if v, ok := ape.Track(); !ok || v != 4 {
		t.Fatalf("Track() = %d, %v; want 4", v, ok)
	}
	if ape.Contains("Disc") {
		t.Fatal("a locator disc number must be ignored")
	}
}

func TestApeVerifyErrorMessages(t *testing.T) {
	cases := map[string][]byte{
		"file has an invalid channel count (must be between 1 and 32 inclusive)": apeTestMac(3990, 0, 1, 100),
		"file contains no frames": apeTestMac(3990, 2, 0, 100),
	}
	for want, data := range cases {
		_, err := apeTestRead(t, data, meta.ParsingModeStrict)
		var pe *ApeParseError
		if !errors.As(err, &pe) || pe.Message != want {
			t.Fatalf("error = %v, want %q", err, want)
		}
	}
}
