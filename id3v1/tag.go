package id3v1

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/tagpos"
	"github.com/subframe7536/lofty-go/internal/util"
	"github.com/subframe7536/lofty-go/lyrics3"
)

var Id3v1TagMarker = []byte("TAG")

// Id3v1Tag is an ID3v1 tag.
type Id3v1Tag struct {
	Title       meta.Option[string]
	Artist      meta.Option[string]
	Album       meta.Option[string]
	Year        meta.Option[uint16]
	Comment     meta.Option[string]
	TrackNumber meta.Option[uint8]
	Genre       meta.Option[uint8]
}

// Id3v1ParseError is returned when an ID3v1 tag fails to parse.
type Id3v1ParseError struct {
	Message string
	Source  error
}

func (e *Id3v1ParseError) Error() string {
	if e.Message != "" {
		return "ID3v1: " + e.Message
	}
	return "failed to parse ID3v1 tag"
}
func (e *Id3v1ParseError) Unwrap() error { return e.Source }

// Id3v1EncodingError is returned when an ID3v1 tag fails to encode.
type Id3v1EncodingError struct {
	Message string
	Source  error
}

func (e *Id3v1EncodingError) Error() string {
	if e.Message != "" {
		return "ID3v1: " + e.Message
	}
	return "failed to write ID3v1 tag"
}
func (e *Id3v1EncodingError) Unwrap() error { return e.Source }

// Id3v1TagParse parses an ID3v1 tag from a 128-byte slice.
func Id3v1TagParse(reader [128]byte, parseMode meta.ParsingMode) (*Id3v1Tag, error) {
	var tag Id3v1Tag
	if !bytes.Equal(reader[:3], Id3v1TagMarker) {
		return nil, &Id3v1ParseError{Source: &meta.FakeTagError{}}
	}
	r := reader[3:]

	tag.Title = id3v1DecodeText(r[:30])
	tag.Artist = id3v1DecodeText(r[30:60])
	tag.Album = id3v1DecodeText(r[60:90])

	year, err := id3v1TryParseYear(r[90:94], parseMode)
	if err != nil {
		return nil, err
	}
	tag.Year = year

	var commentRange []byte
	if r[122] == 0 && r[123] != 0 {
		tag.TrackNumber = meta.Some(r[123])
		commentRange = r[94:123]
	} else {
		commentRange = r[94:124]
	}
	tag.Comment = id3v1DecodeText(commentRange)

	if r[124] < uint8(len(Id3v1Genres)) { // #nosec G115 -- Id3v1Genres is a fixed table of well under 256 entries, so its length fits in uint8
		tag.Genre = meta.Some(r[124])
	}
	return &tag, nil
}

func id3v1DecodeText(data []byte) meta.Option[string] {
	firstNullPos := len(data)
	if i := bytes.IndexByte(data, 0); i >= 0 {
		if i == 0 {
			return meta.None[string]()
		}
		firstNullPos = i
	}
	return meta.Some(util.Latin1Decode(data[:firstNullPos]))
}

func id3v1TryParseYear(input []byte, parseMode meta.ParsingMode) (meta.Option[uint16], error) {
	numDigits, year := util.AsciiNumber(input)
	if numDigits != 4 {
		if parseMode == meta.ParsingModeStrict {
			return meta.None[uint16](), &Id3v1ParseError{Message: "expected 4 digit year field"}
		}
		return meta.None[uint16](), nil
	}
	return meta.Some(uint16(year)), nil // #nosec G115 -- exactly 4 ASCII digits are enforced above, so year is at most 9999
}

// Tag converts the [Id3v1Tag] to a generic [Tag]. It is non-destructive;
// use [Id3v1Tag.SplitTag] for the destructive conversion.
func (t *Id3v1Tag) Tag() *meta.Tag {
	clone := *t
	_, tag := (&clone).SplitTag()
	return tag
}

// SplitTag destructively moves all representable fields into a generic [Tag],
// mirroring Rust's `SplitTag::split_tag`. ID3v1 has no format-specific
// remainder, so the receiver is left empty and returned as the empty remainder.
func (t *Id3v1Tag) SplitTag() (*Id3v1Tag, *meta.Tag) {
	tag := meta.NewTag(meta.TagTypeID3v1)
	if s, ok := t.Title.Get(); ok {
		tag.InsertText(meta.ItemKeyTrackTitle, s)
		t.Title = meta.None[string]()
	}
	if s, ok := t.Artist.Get(); ok {
		tag.InsertText(meta.ItemKeyTrackArtist, s)
		t.Artist = meta.None[string]()
	}
	if s, ok := t.Album.Get(); ok {
		tag.InsertText(meta.ItemKeyAlbumTitle, s)
		t.Album = meta.None[string]()
	}
	if y, ok := t.Year.Get(); ok {
		tag.InsertText(meta.ItemKeyYear, util.Itoa(int(y)))
		t.Year = meta.None[uint16]()
	}
	if s, ok := t.Comment.Get(); ok {
		tag.InsertText(meta.ItemKeyComment, s)
		t.Comment = meta.None[string]()
	}
	if n, ok := t.TrackNumber.Get(); ok {
		tag.PushUnchecked(meta.NewTagItem(meta.ItemKeyTrackNumber, meta.ItemValueText(util.Itoa(int(n)))))
		t.TrackNumber = meta.None[uint8]()
	}
	if g, ok := t.Genre.Get(); ok {
		// Like Rust, the genre slot is consumed even when the index is out of range.
		if int(g) < len(Id3v1Genres) {
			tag.InsertText(meta.ItemKeyGenre, Id3v1Genres[g])
		}
		t.Genre = meta.None[uint8]()
	}
	return t, tag
}

// MergeTag merges a generic [Tag] into an ID3v1 tag. The ID3v1 split
// remainder is empty, mirroring Rust's unit remainder.
func (t *Id3v1Tag) MergeTag(tag *meta.Tag) *Id3v1Tag {
	return Id3v1TagFromTag(tag)
}

// NewId3v1Tag creates an empty [Id3v1Tag].
func NewId3v1Tag() *Id3v1Tag { return &Id3v1Tag{} }

// TagType returns [meta.TagTypeID3v1].
func (t *Id3v1Tag) TagType() meta.TagType { return meta.TagTypeID3v1 }

// IsEmpty reports whether all fields of the tag are unset.
func (t *Id3v1Tag) IsEmpty() bool { return t.isEmpty() }

// Len returns the number of populated fields in the tag.
func (t *Id3v1Tag) Len() int {
	n := 0
	if t.Title.IsSome() {
		n++
	}
	if t.Artist.IsSome() {
		n++
	}
	if t.Album.IsSome() {
		n++
	}
	if t.Year.IsSome() {
		n++
	}
	if t.Comment.IsSome() {
		n++
	}
	if t.TrackNumber.IsSome() {
		n++
	}
	if t.Genre.IsSome() {
		n++
	}
	return n
}

// Clear resets all fields of the tag.
func (t *Id3v1Tag) Clear() { *t = Id3v1Tag{} }

// Contains reports whether the field corresponding to `key` is populated.
func (t *Id3v1Tag) Contains(key meta.ItemKey) bool {
	switch key {
	case meta.ItemKeyTrackTitle:
		return t.Title.IsSome()
	case meta.ItemKeyTrackArtist:
		return t.Artist.IsSome()
	case meta.ItemKeyAlbumTitle:
		return t.Album.IsSome()
	case meta.ItemKeyYear:
		return t.Year.IsSome()
	case meta.ItemKeyComment:
		return t.Comment.IsSome()
	case meta.ItemKeyTrackNumber:
		return t.TrackNumber.IsSome()
	case meta.ItemKeyGenre:
		return t.Genre.IsSome()
	default:
		return false
	}
}

// SetTitle sets the title.
func (t *Id3v1Tag) SetTitle(value string) { t.Title = meta.Some(value) }

// RemoveTitle clears the title.
func (t *Id3v1Tag) RemoveTitle() { t.Title = meta.None[string]() }

// SetArtist sets the artist.
func (t *Id3v1Tag) SetArtist(value string) { t.Artist = meta.Some(value) }

// RemoveArtist clears the artist.
func (t *Id3v1Tag) RemoveArtist() { t.Artist = meta.None[string]() }

// SetAlbum sets the album.
func (t *Id3v1Tag) SetAlbum(value string) { t.Album = meta.Some(value) }

// RemoveAlbum clears the album.
func (t *Id3v1Tag) RemoveAlbum() { t.Album = meta.None[string]() }

// SetComment sets the comment.
func (t *Id3v1Tag) SetComment(value string) { t.Comment = meta.Some(value) }

// RemoveComment clears the comment.
func (t *Id3v1Tag) RemoveComment() { t.Comment = meta.None[string]() }

// Track returns the track number.
func (t *Id3v1Tag) Track() (uint32, bool) {
	if n, ok := t.TrackNumber.Get(); ok {
		return uint32(n), true
	}
	return 0, false
}

// SetTrack sets the track number, truncating to a byte like Rust's
// `value as u8`.
func (t *Id3v1Tag) SetTrack(value uint32) {
	t.TrackNumber = meta.Some(uint8(value)) // #nosec G115 -- mirrors Rust `value as u8`; truncation is intentional parity
}

// RemoveTrack clears the track number.
func (t *Id3v1Tag) RemoveTrack() { t.TrackNumber = meta.None[uint8]() }

// SetGenre sets the genre by case-insensitive lookup in [Id3v1Genres].
// Unknown genre strings are ignored (matching Rust `Id3v1Tag::set_genre`).
func (t *Id3v1Tag) SetGenre(value string) {
	for i, g := range Id3v1Genres {
		if strings.EqualFold(g, value) {
			t.Genre = meta.Some(uint8(i))
			return
		}
	}
}

// RemoveGenre clears the genre.
func (t *Id3v1Tag) RemoveGenre() { t.Genre = meta.None[uint8]() }

// Date returns the year as a [Timestamp].
func (t *Id3v1Tag) Date() meta.Option[meta.Timestamp] {
	if y, ok := t.Year.Get(); ok {
		return meta.Some(meta.Timestamp{Year: y})
	}
	return meta.None[meta.Timestamp]()
}

// SetDate sets the year from a [Timestamp].
func (t *Id3v1Tag) SetDate(value meta.Timestamp) { t.Year = meta.Some(value.Year) }

// RemoveDate clears the year.
func (t *Id3v1Tag) RemoveDate() { t.Year = meta.None[uint16]() }

// DumpTo writes the tag to a writer.
func (t *Id3v1Tag) DumpTo(writer io.Writer, writeOptions meta.WriteOptions) error {
	data, err := id3v1Encode(t, writeOptions)
	if err != nil {
		return err
	}
	_, err = writer.Write(data)
	return err
}

// Id3v1TagFromTag converts a generic [Tag] to an [Id3v1Tag].
func Id3v1TagFromTag(input *meta.Tag) *Id3v1Tag {
	input = input.Clone()
	take := func(k meta.ItemKey) meta.Option[string] {
		if s := input.TakeStrings(k); len(s) > 0 {
			return meta.Some(s[0])
		}
		return meta.None[string]()
	}
	tag := &Id3v1Tag{
		Title:   take(meta.ItemKeyTrackTitle),
		Artist:  take(meta.ItemKeyTrackArtist),
		Album:   take(meta.ItemKeyAlbumTitle),
		Comment: take(meta.ItemKeyComment),
	}
	if s, ok := input.GetString(meta.ItemKeyYear); ok {
		if n, ok := parseUint(s, 16); ok {
			tag.Year = meta.Some(uint16(n)) // #nosec G115 -- parseUint(s, 16) bit-width-limits the value to 16 bits
		}
	}
	if tag.Year.IsNone() {
		if d, ok := input.Date().Get(); ok {
			tag.Year = meta.Some(d.Year)
		}
	}
	if s, ok := input.GetString(meta.ItemKeyTrackNumber); ok {
		if n, ok := parseUint(s, 8); ok {
			tag.TrackNumber = meta.Some(uint8(n)) // #nosec G115 -- parseUint(s, 8) bit-width-limits the value to 8 bits
		}
	}
	if g, ok := input.GetString(meta.ItemKeyGenre); ok {
		tag.Genre = genreIndex(g)
	}
	return tag
}

// genreIndex maps a genre name to its ID3v1 index (exact match), falling back
// to a numeric string that fits a u8, like Rust's `Id3v1Tag::from(Tag)`.
func genreIndex(g string) meta.Option[uint8] {
	for i, genre := range Id3v1Genres {
		if genre == g {
			return meta.Some(uint8(i))
		}
	}
	if n, ok := parseUint(g, 8); ok {
		return meta.Some(uint8(n)) // #nosec G115 -- parseUint(g, 8) already bounds n to 8 bits
	}
	return meta.None[uint8]()
}

// parseUint parses like Rust's `str::parse::<uN>()`: base 10, an optional
// leading '+', no whitespace, and values must fit in `bits`.
func parseUint(s string, bits int) (uint64, bool) {
	if len(s) > 1 && s[0] == '+' {
		s = s[1:]
	}
	n, err := strconv.ParseUint(s, 10, bits)
	return n, err == nil
}

// truncateRunes returns the first n characters of s.
func truncateRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func (t *Id3v1Tag) isEmpty() bool {
	return t.Title.IsNone() &&
		t.Artist.IsNone() &&
		t.Album.IsNone() &&
		t.Year.IsNone() &&
		t.Comment.IsNone() &&
		t.TrackNumber.IsNone() &&
		t.Genre.IsNone()
}

func id3v1Encode(tag *Id3v1Tag, writeOptions meta.WriteOptions) ([]byte, error) {
	encodeField := func(field meta.Option[string], len_ int) ([]byte, error) {
		buf := make([]byte, len_)
		if s, ok := field.Get(); ok {
			if utf8.RuneCountInString(s) > len_ {
				if !writeOptions.ImplicitTruncation {
					return nil, &Id3v1EncodingError{Source: &meta.TooMuchDataError{}}
				}
				// Rust encodes lazily and takes `len_` chars, so characters
				// past the cut are never checked for encodability.
				s = truncateRunes(s, len_)
			}
			enc, err := util.Latin1Encode(s, writeOptions.LossyTextEncoding)
			if err != nil {
				return nil, &Id3v1EncodingError{Source: err}
			}
			copy(buf, enc)
		}
		return buf, nil
	}

	var writer bytes.Buffer
	writer.Write(Id3v1TagMarker)

	title, err := encodeField(tag.Title, 30)
	if err != nil {
		return nil, err
	}
	writer.Write(title)

	artist, err := encodeField(tag.Artist, 30)
	if err != nil {
		return nil, err
	}
	writer.Write(artist)

	album, err := encodeField(tag.Album, 30)
	if err != nil {
		return nil, err
	}
	writer.Write(album)

	// Zero-padded to four digits and clamped to 9999 (Rust: `min(year, 9999)`)
	var year [4]byte
	if y, ok := tag.Year.Get(); ok {
		y = min(y, 9999)
		for i := 3; i >= 0; i-- {
			year[i] = '0' + byte(y%10)
			y /= 10
		}
	}
	writer.Write(year[:])

	comment, err := encodeField(tag.Comment, 28)
	if err != nil {
		return nil, err
	}
	writer.Write(comment)

	var track [2]byte
	if n, ok := tag.TrackNumber.Get(); ok {
		track[1] = n
	}
	writer.Write(track[:])

	if g, ok := tag.Genre.Get(); ok {
		writer.WriteByte(g)
	} else {
		writer.WriteByte(255)
	}

	return writer.Bytes(), nil
}

// FindId3v1 searches for an ID3v1 tag at the end of the reader.
func FindId3v1(reader io.ReadSeeker, read bool, parseMode meta.ParsingMode) (*Id3v1Tag, int64, int64, bool, error) {
	start, end, found, err := tagpos.LocateId3v1(reader)
	if err != nil || !found {
		return nil, 0, 0, false, err
	}
	var tag *Id3v1Tag
	if read {
		var buf [128]byte
		if _, err := io.ReadFull(reader, buf[:]); err != nil {
			return nil, 0, 0, false, err
		}
		t, err := Id3v1TagParse(buf, parseMode)
		if err != nil {
			return nil, 0, 0, false, err
		}
		tag = t
		if _, err := reader.Seek(-128, io.SeekEnd); err != nil {
			return nil, 0, 0, false, err
		}
	}
	return tag, start, end, true, nil
}

func init() {
	meta.RegisterTagDumper(meta.TagTypeID3v1, func(tag *meta.Tag, writer io.Writer, writeOptions meta.WriteOptions) error {
		t := Id3v1TagFromTag(tag)
		b, err := id3v1Encode(t, writeOptions)
		if err != nil {
			return err
		}
		_, err = writer.Write(b)
		return err
	})
}

// WriteId3v1 writes an ID3v1 tag into a file.
func WriteId3v1(file meta.FileLike, tag *Id3v1Tag, writeOptions meta.WriteOptions) error {
	var existingRange [2]int64
	_, start, end, found, err := FindId3v1(file, false, writeOptions.ParseOptions.ParsingMode)
	if err != nil {
		return &meta.FileEncodingError{Source: &meta.TagParseError{TagType: meta.TagTypeID3v1, HasTagType: true, Source: err}}
	}
	if found {
		existingRange = [2]int64{start, end}
	}

	if tag.isEmpty() {
		if !found {
			return nil
		}
		// Strip Lyrics3 too — Lyrics3 is an extension of ID3v1.
		lyrStart, _, _, lyrFound, err := lyrics3.FindLyrics3(file, false, writeOptions.ParseOptions)
		if err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		if lyrFound {
			existingRange[0] = lyrStart
		}
		return meta.Splice(file, uint64(existingRange[0]), uint64(existingRange[1]), nil) // #nosec G115 -- tag positions are non-negative file offsets returned by the tag locators
	}

	encoded, err := id3v1Encode(tag, writeOptions)
	if err != nil {
		return &meta.FileEncodingError{Source: &meta.TagEncodingError{TagType: meta.TagTypeID3v1, HasTagType: true, Source: err}}
	}
	_, err = file.Write(encoded)
	return err
}

// --- ID3v1 genres ---

var Id3v1Genres = []string{
	"Blues", "Classic rock", "Country", "Dance", "Disco", "Funk", "Grunge", "Hip-Hop",
	"Jazz", "Metal", "New Age", "Oldies", "Other", "Pop", "R&B", "Rap", "Reggae", "Rock",
	"Techno", "Industrial", "Alternative", "Ska", "Death metal", "Pranks", "Soundtrack",
	"Euro-Techno", "Ambient", "Trip-Hop", "Vocal", "Jazz & Funk", "Fusion", "Trance",
	"Classical", "Instrumental", "Acid", "House", "Game", "Sound clip", "Gospel", "Noise",
	"Alternative Rock", "Bass", "Soul", "Punk", "Space", "Meditative", "Instrumental Pop",
	"Instrumental Rock", "Ethnic", "Gothic", "Darkwave", "Techno-Industrial", "Electronic",
	"Pop-Folk", "Eurodance", "Dream", "Southern Rock", "Comedy", "Cult", "Gangsta", "Top 40",
	"Christian Rap", "Pop/Funk", "Jungle", "Native US", "Cabaret", "New Wave", "Psychedelic",
	"Rave", "Show tunes", "Trailer", "Lo-Fi", "Tribal", "Acid Punk", "Acid Jazz", "Polka",
	"Retro", "Musical", "Rock ’n’ Roll", "Hard Rock", "Folk", "Folk-Rock", "National Folk",
	"Swing", "Fast Fusion", "Bebop", "Latin", "Revival", "Celtic", "Bluegrass", "Avantgarde",
	"Gothic Rock", "Progressive Rock", "Psychedelic Rock", "Symphonic Rock", "Slow rock",
	"Big Band", "Chorus", "Easy Listening", "Acoustic", "Humour", "Speech", "Chanson",
	"Opera", "Chamber music", "Sonata", "Symphony", "Booty bass", "Primus", "Porn groove",
	"Satire", "Slow jam", "Club", "Tango", "Samba", "Folklore", "Ballad", "Power Ballad",
	"Rhythmic Soul", "Freestyle", "Duet", "Punk Rock", "Drum Solo", "A cappella",
	"Euro-House", "Dance Hall", "Goa music", "Drum & Bass", "Club-House", "Hardcore Techno",
	"Terror", "Indie", "BritPop", "Negerpunk", "Polsk Punk", "Beat", "Christian Gangsta Rap",
	"Heavy Metal", "Black Metal", "Crossover", "Contemporary Christian", "Christian rock",
	"Merengue", "Salsa", "Thrash Metal", "Anime", "Jpop", "Synthpop", "Abstract", "Art Rock",
	"Baroque", "Bhangra", "Big beat", "Breakbeat", "Chillout", "Downtempo", "Dub", "EBM",
	"Eclectic", "Electro", "Electroclash", "Emo", "Experimental", "Garage", "Global", "IDM",
	"Illbient", "Industro-Goth", "Jam Band", "Krautrock", "Leftfield", "Lounge", "Math Rock",
	"New Romantic", "Nu-Breakz", "Post-Punk", "Post-Rock", "Psytrance", "Shoegaze",
	"Space Rock", "Trop Rock", "World Music", "Neoclassical", "Audiobook", "Audio theatre",
	"Neue Deutsche Welle", "Podcast", "Indie-Rock", "G-Funk", "Dubstep", "Garage Rock",
	"Psybient",
}

// SaveTo writes the tag to a [FileLike], mirroring Rust `TagExt::save_to`.
func (t *Id3v1Tag) SaveTo(file meta.FileLike, writeOptions meta.WriteOptions) error {
	vf, err := meta.NewVerifiedFile(file, writeOptions.ParseOptions)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	format := vf.Format()
	support := format.TagSupport(meta.TagTypeID3v1)
	if support == meta.TagSupportUnsupported || (!support.IsWritable() && !t.isEmpty()) {
		return &meta.FileEncodingError{FileType: format, Source: &meta.UnsupportedTagError{}}
	}
	return WriteId3v1(file, t, writeOptions)
}

// SaveToPath writes the tag to a path.
func (t *Id3v1Tag) SaveToPath(path string, writeOptions meta.WriteOptions) error {
	vf, f, err := meta.VerifiedFileFromPath(path, writeOptions.ParseOptions)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	defer f.Close()
	format := vf.Format()
	support := format.TagSupport(meta.TagTypeID3v1)
	if support == meta.TagSupportUnsupported || (!support.IsWritable() && !t.isEmpty()) {
		return &meta.FileEncodingError{FileType: format, Source: &meta.UnsupportedTagError{}}
	}
	return WriteId3v1(vf.File(), t, writeOptions)
}

// RemoveFrom removes an ID3v1 tag from a [FileLike].
func (t *Id3v1Tag) RemoveFrom(file meta.FileLike, writeOptions meta.WriteOptions) error {
	return meta.TagTypeID3v1.RemoveFrom(file, writeOptions)
}

// RemoveFromPath removes an ID3v1 tag from a path.
func (t *Id3v1Tag) RemoveFromPath(path string, writeOptions meta.WriteOptions) error {
	return meta.TagTypeID3v1.RemoveFromPath(path, writeOptions)
}
