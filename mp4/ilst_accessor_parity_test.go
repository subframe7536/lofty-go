package mp4

import "testing"

// Rust's accessors and `get_flag` only look at `atom.data().next()`.
func TestIlstAccessorsUseFirstDataOnly(t *testing.T) {
	l := NewIlst()
	l.Insert(Atom{FourccIdent("©ART"), []AtomData{
		{Kind: AtomDataUnknown, Code: 0, Data: []byte{1}},
		{Kind: AtomDataUTF8, Text: "later"},
	}})
	if v, ok := l.Artist(); ok {
		t.Fatalf("Artist() = %q, want none when the first value is not text", v)
	}

	l.Insert(Atom{Mp4FlagCompilation, []AtomData{
		{Kind: AtomDataUTF8, Text: "1"},
		{Kind: AtomDataBool, Bool: true},
	}})
	if _, ok := l.GetFlag(Mp4FlagCompilation); ok {
		t.Fatal("GetFlag must ignore a bool that is not the first value")
	}
	if l.IsCompilation() {
		t.Fatal("IsCompilation() = true, want false")
	}
}
