package iff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/big"
	"slices"
	"sort"
	"time"

	"github.com/subframe7536/lofty-go/id3v2"
	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/util"
)

const (
	iffChunkHeader64Size = 12
	dffFirstChunkLen     = iffChunkHeader64Size + 4 // "FRM8" + 8-byte size + "DSD "
	dffDstFixedFPS       = 75
)

// DffParseError is returned when parsing a DFF (DSDIFF) file fails.
type DffParseError struct {
	Message string
	Source  error
}

func (e *DffParseError) Error() string {
	if e.Message != "" {
		return "failed to parse DFF file: " + e.Message
	}
	if e.Source != nil {
		return "failed to parse DFF file: " + e.Source.Error()
	}
	return "failed to parse DFF file"
}

func (e *DffParseError) Unwrap() error { return e.Source }

// DffTextChunksParseError is returned when parsing DFF text chunks fails.
type DffTextChunksParseError struct {
	Message string
	Source  error
}

func (e *DffTextChunksParseError) Error() string {
	if e.Message != "" {
		return "failed to parse DFF text chunks tag: " + e.Message
	}
	if e.Source != nil {
		return "failed to parse DFF text chunks tag: " + e.Source.Error()
	}
	return "failed to parse DFF text chunks tag"
}

func (e *DffTextChunksParseError) Unwrap() error { return e.Source }

// DffCompressionType is the compression algorithm used for DFF audio data.
type DffCompressionType struct {
	id   [4]byte
	name string
}

var (
	// DffCompressionNone is uncompressed, plain DSD audio data.
	DffCompressionNone = DffCompressionType{id: [4]byte{'D', 'S', 'D', ' '}, name: "not compressed"}
	// DffCompressionDst is DST-encoded audio data.
	DffCompressionDst = DffCompressionType{id: [4]byte{'D', 'S', 'T', ' '}, name: "DST Encoded"}
)

// DffCompressionOther constructs a catch-all [DffCompressionType] for an unknown compression algorithm.
func DffCompressionOther(id [4]byte, name string) DffCompressionType {
	return DffCompressionType{id: id, name: name}
}

// CompressionName returns the human-readable compression name.
func (t DffCompressionType) CompressionName() string {
	switch t.id {
	case [4]byte{}, [4]byte{'D', 'S', 'D', ' '}:
		return "not compressed"
	case [4]byte{'D', 'S', 'T', ' '}:
		return "DST Encoded"
	default:
		return t.name
	}
}

// ID returns the 4-byte compression identifier.
func (t DffCompressionType) ID() [4]byte {
	if t.id == ([4]byte{}) {
		return [4]byte{'D', 'S', 'D', ' '}
	}
	return t.id
}

// DffProperties holds a DFF (DSDIFF) file's audio properties.
type DffProperties struct {
	Duration        time.Duration
	OverallBitrate  uint32
	AudioBitrate    uint32
	SampleRate      uint32
	SampleCount     uint64
	Channels        uint16
	ChannelMask     meta.Option[meta.ChannelMask]
	CompressionType DffCompressionType
}

// FileProperties converts to generic [meta.FileProperties].
func (p DffProperties) FileProperties() meta.FileProperties {
	bitDepth := meta.None[uint8]()
	if p.Channels > 0 {
		bitDepth = meta.Some[uint8](1)
	}
	channels := meta.None[uint8]()
	if p.Channels <= math.MaxUint8 {
		channels = meta.Some(uint8(p.Channels))
	}
	return meta.NewFileProperties(
		p.Duration,
		meta.Some(p.OverallBitrate),
		meta.Some(p.AudioBitrate),
		meta.Some(p.SampleRate),
		bitDepth,
		channels,
		p.ChannelMask,
	)
}

// SoundSourceReference is the reference type of a sound-source [DffComment].
type SoundSourceReference uint16

const (
	SoundSourceDsdRecording      SoundSourceReference = 0
	SoundSourceAnalogueRecording SoundSourceReference = 1
	SoundSourcePcmRecording      SoundSourceReference = 2
)

// FileHistoryReference is the reference type of a file-history [DffComment].
type FileHistoryReference uint16

const (
	FileHistoryGeneralRemark       FileHistoryReference = 0
	FileHistoryOperatorName        FileHistoryReference = 1
	FileHistoryCreatingMachineName FileHistoryReference = 2
	FileHistoryTimeZoneInformation FileHistoryReference = 3
	FileHistoryFileRevision        FileHistoryReference = 4
)

// DffCommentType kind constants.
const (
	DffCommentKindGeneral     uint16 = 0
	DffCommentKindChannel     uint16 = 1
	DffCommentKindSoundSource uint16 = 2
	DffCommentKindFileHistory uint16 = 3
)

// DffCommentType describes the type and reference of a DFF [DffComment].
type DffCommentType struct {
	Kind      uint16
	Reference uint16
}

// DffCommentGeneral returns a general comment type.
func DffCommentGeneral() DffCommentType {
	return DffCommentType{Kind: DffCommentKindGeneral}
}

// DffCommentChannel returns a channel-specific comment type.
func DffCommentChannel(channel uint16) DffCommentType {
	return DffCommentType{Kind: DffCommentKindChannel, Reference: channel}
}

// DffCommentSoundSource returns a sound-source comment type.
func DffCommentSoundSource(ref SoundSourceReference) DffCommentType {
	return DffCommentType{Kind: DffCommentKindSoundSource, Reference: uint16(ref)}
}

// DffCommentFileHistory returns a file-history comment type.
func DffCommentFileHistory(ref FileHistoryReference) DffCommentType {
	return DffCommentType{Kind: DffCommentKindFileHistory, Reference: uint16(ref)}
}

// DffCommentOther returns a reserved/custom comment type.
func DffCommentOther(ty, reference uint16) DffCommentType {
	return DffCommentType{Kind: ty, Reference: reference}
}

// DffComment represents a single entry in a DFF `COMT` chunk.
type DffComment struct {
	Timestamp meta.Timestamp
	Type      DffCommentType
	Text      string
}

// DffTextTag represents DFF text chunks (`DIIN`/`DIAR`/`DITI` and `COMT`).
type DffTextTag struct {
	ArtistVal meta.Option[string]
	TitleVal  meta.Option[string]
	Comments  []DffComment
}

// NewDffTextTag creates a new empty [DffTextTag].
func NewDffTextTag() *DffTextTag { return &DffTextTag{} }

// TagType returns [meta.TagTypeDffText].
func (t *DffTextTag) TagType() meta.TagType { return meta.TagTypeDffText }

// Len returns the number of populated fields plus comments.
func (t *DffTextTag) Len() int {
	n := len(t.Comments)
	if t.TitleVal.IsSome() {
		n++
	}
	if t.ArtistVal.IsSome() {
		n++
	}
	return n
}

// Contains reports whether the tag contains the given [meta.ItemKey].
func (t *DffTextTag) Contains(key meta.ItemKey) bool {
	switch key {
	case meta.ItemKeyTrackTitle:
		return t.TitleVal.IsSome()
	case meta.ItemKeyTrackArtist:
		return t.ArtistVal.IsSome()
	default:
		return false
	}
}

// IsEmpty reports whether the tag has no artist, title, or comments.
func (t *DffTextTag) IsEmpty() bool {
	return t.ArtistVal.IsNone() && t.TitleVal.IsNone() && len(t.Comments) == 0
}

// Clear removes all fields and comments from the tag.
func (t *DffTextTag) Clear() {
	t.ArtistVal = meta.None[string]()
	t.TitleVal = meta.None[string]()
	t.Comments = nil
}

// Artist returns the track artist (`DIAR`).
func (t *DffTextTag) Artist() (string, bool) { return t.ArtistVal.Get() }

// SetArtist sets the track artist (`DIAR`).
func (t *DffTextTag) SetArtist(value string) { t.ArtistVal = meta.Some(value) }

// RemoveArtist clears the track artist (`DIAR`).
func (t *DffTextTag) RemoveArtist() { t.ArtistVal = meta.None[string]() }

// Title returns the track title (`DITI`).
func (t *DffTextTag) Title() (string, bool) { return t.TitleVal.Get() }

// SetTitle sets the track title (`DITI`).
func (t *DffTextTag) SetTitle(value string) { t.TitleVal = meta.Some(value) }

// RemoveTitle clears the track title (`DITI`).
func (t *DffTextTag) RemoveTitle() { t.TitleVal = meta.None[string]() }

func (t *DffTextTag) clone() *DffTextTag {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Comments = slices.Clone(t.Comments)
	return &cp
}

// CloneCompanion implements [meta.CompanionCloner].
func (t *DffTextTag) CloneCompanion() any { return t.clone() }

// SplitTag splits a [DffTextTag] into its unconvertible remainder (comments)
// and a generic [meta.Tag].
func (t *DffTextTag) SplitTag() (*DffTextTag, *meta.Tag) {
	tag := meta.NewTag(meta.TagTypeDffText)
	rem := t.clone()
	if s, ok := rem.TitleVal.Get(); ok {
		tag.PushUnchecked(meta.NewTagItem(meta.ItemKeyTrackTitle, meta.ItemValueText(s)))
		rem.TitleVal = meta.None[string]()
	}
	if s, ok := rem.ArtistVal.Get(); ok {
		tag.PushUnchecked(meta.NewTagItem(meta.ItemKeyTrackArtist, meta.ItemValueText(s)))
		rem.ArtistVal = meta.None[string]()
	}
	return rem, tag
}

// MergeTag merges a generic [meta.Tag] into this remainder, returning a
// complete [DffTextTag].
func (t *DffTextTag) MergeTag(tag *meta.Tag) *DffTextTag {
	var merged DffTextTag
	if t != nil {
		merged = *t.clone()
	}
	if merged.TitleVal.IsNone() {
		if s, ok := tag.GetString(meta.ItemKeyTrackTitle); ok {
			merged.TitleVal = meta.Some(s)
		}
	}
	if merged.ArtistVal.IsNone() {
		if s, ok := tag.GetString(meta.ItemKeyTrackArtist); ok {
			merged.ArtistVal = meta.Some(s)
		}
	}
	return &merged
}

// Tag converts a [DffTextTag] to a generic [meta.Tag].
func (t *DffTextTag) Tag() *meta.Tag {
	rem, tag := t.SplitTag()
	if util.GetGlobalOptions().PreserveFormatSpecificItems && !rem.IsEmpty() {
		tag.SetCompanionTag(rem)
	}
	return tag
}

// DffTextTagFromTag converts a generic [meta.Tag] to a [DffTextTag].
func DffTextTagFromTag(input *meta.Tag) *DffTextTag {
	if util.GetGlobalOptions().PreserveFormatSpecificItems {
		if comp, ok := input.CompanionTag().(*DffTextTag); ok && comp != nil {
			return comp.MergeTag(input)
		}
	}
	return (&DffTextTag{}).MergeTag(input)
}

func dffTextFromGeneric(tag *meta.Tag) *DffTextTag {
	out := &DffTextTag{}
	if s, ok := tag.GetString(meta.ItemKeyTrackArtist); ok {
		out.ArtistVal = meta.Some(s)
	}
	if s, ok := tag.GetString(meta.ItemKeyTrackTitle); ok {
		out.TitleVal = meta.Some(s)
	}
	if comp, ok := tag.CompanionTag().(*DffTextTag); ok && comp != nil {
		out.Comments = slices.Clone(comp.Comments)
	}
	return out
}

// DumpTo serializes the [DffTextTag] chunks (`COMT` + `DIIN`) to writer.
func (t *DffTextTag) DumpTo(writer io.Writer, _ meta.WriteOptions) error {
	comt, err := dffEncodeComt(t.Comments)
	if err != nil {
		return &meta.TagEncodingError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}
	}
	masterItems, err := dffEncodeMasterInfoItems(t.ArtistVal, t.TitleVal)
	if err != nil {
		return &meta.TagEncodingError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}
	}
	var out bytes.Buffer
	out.Write(comt)
	if len(masterItems) > 0 {
		out.WriteString("DIIN")
		var sz [8]byte
		binary.BigEndian.PutUint64(sz[:], uint64(len(masterItems)))
		out.Write(sz[:])
		out.Write(masterItems)
	}
	if _, err := writer.Write(out.Bytes()); err != nil {
		return &meta.TagEncodingError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}
	}
	return nil
}

// SaveTo writes the [DffTextTag] into a DFF file.
func (t *DffTextTag) SaveTo(file meta.FileLike, writeOptions meta.WriteOptions) error {
	vf, err := meta.NewVerifiedFile(file, writeOptions.ParseOptions)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	format := vf.Format()
	support := format.TagSupport(meta.TagTypeDffText)
	if support == meta.TagSupportUnsupported || (!support.IsWritable() && !t.IsEmpty()) {
		return &meta.FileEncodingError{FileType: format, Source: &meta.UnsupportedTagError{}}
	}
	return dffWriteTextChunks(vf.File(), t, writeOptions)
}

// SaveToPath writes the [DffTextTag] into a DFF file at path.
func (t *DffTextTag) SaveToPath(path string, writeOptions meta.WriteOptions) error {
	vf, f, err := meta.VerifiedFileFromPath(path, writeOptions.ParseOptions)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	defer f.Close()
	format := vf.Format()
	support := format.TagSupport(meta.TagTypeDffText)
	if support == meta.TagSupportUnsupported || (!support.IsWritable() && !t.IsEmpty()) {
		return &meta.FileEncodingError{FileType: format, Source: &meta.UnsupportedTagError{}}
	}
	return dffWriteTextChunks(vf.File(), t, writeOptions)
}

// RemoveFrom removes DFF text chunks from file.
func (t *DffTextTag) RemoveFrom(file meta.FileLike, writeOptions meta.WriteOptions) error {
	return meta.TagTypeDffText.RemoveFrom(file, writeOptions)
}

// RemoveFromPath removes DFF text chunks from the file at path.
func (t *DffTextTag) RemoveFromPath(path string, writeOptions meta.WriteOptions) error {
	return meta.TagTypeDffText.RemoveFromPath(path, writeOptions)
}

// DffFile represents a parsed DFF (DSDIFF) file.
type DffFile struct {
	TextChunks meta.Option[*DffTextTag]
	ID3v2      meta.Option[*id3v2.Id3v2Tag]
	Properties DffProperties
}

// FileType returns [meta.FileTypeDff].
func (f *DffFile) FileType() meta.FileType { return meta.FileTypeDff }

// GetProperties returns generic [meta.FileProperties].
func (f *DffFile) GetProperties() *meta.FileProperties {
	p := f.Properties.FileProperties()
	return &p
}

// ContainsTag reports whether the file contains any tag.
func (f *DffFile) ContainsTag() bool { return f.TextChunks.IsSome() || f.ID3v2.IsSome() }

// ContainsTagType reports whether the file contains a tag of type t.
func (f *DffFile) ContainsTagType(t meta.TagType) bool {
	switch t {
	case meta.TagTypeDffText:
		return f.TextChunks.IsSome()
	case meta.TagTypeID3v2:
		return f.ID3v2.IsSome()
	}
	return false
}

// TaggedFile converts to a generic [meta.TaggedFile].
func (f *DffFile) TaggedFile() *meta.TaggedFile {
	var tags []*meta.Tag
	if t, ok := f.TextChunks.Get(); ok {
		tags = append(tags, t.Tag())
	}
	if t, ok := f.ID3v2.Get(); ok {
		tags = append(tags, t.Tag())
	}
	return meta.NewTaggedFile(meta.FileTypeDff, tags, *f.GetProperties())
}

// SavePath saves all tags in the file to path.
func (f *DffFile) SavePath(path string, wo meta.WriteOptions) error {
	return meta.SaveToPath(path, f, wo)
}

// TagTypes returns the tag types present in the file.
func (f *DffFile) TagTypes() []meta.TagType {
	return meta.PresentTagTypes(f.ContainsTagType, meta.TagTypeDffText, meta.TagTypeID3v2)
}

// Conflicts returns tag type conflicts (none for DFF).
func (f *DffFile) Conflicts() [][2]meta.TagType { return nil }

// SaveFile saves all tags in the file to a [meta.FileLike].
func (f *DffFile) SaveFile(file meta.FileLike, wo meta.WriteOptions) error {
	if t, ok := f.TextChunks.Get(); ok {
		if err := t.SaveTo(file, wo); err != nil {
			return err
		}
	}
	if t, ok := f.ID3v2.Get(); ok {
		if err := t.SaveTo(file, wo); err != nil {
			return err
		}
	}
	return nil
}

// RemoveFromPath removes a tag type from the DFF file at path.
func (f *DffFile) RemoveFromPath(path string, t meta.TagType) error {
	return t.RemoveFromPath(path, meta.NewWriteOptions())
}

// --- 64-bit IFF chunk iterator ---

type iffChunks64 struct {
	reader        io.ReadSeeker
	totalSize     uint64
	remainingSize uint64
	curChunkSize  uint64
	curChunkRem   uint64
}

type iffChunk64 struct {
	parent *iffChunks64
	fourcc [4]byte
	start  uint64
	size   uint64
}

func newIffChunks64(reader io.ReadSeeker, totalSize uint64) *iffChunks64 {
	return &iffChunks64{
		reader:        reader,
		totalSize:     totalSize,
		remainingSize: totalSize,
	}
}

func (c *iffChunks64) streamPosition() uint64 {
	return c.totalSize - c.remainingSize
}

func (c *iffChunks64) skip() error {
	if c.curChunkRem > 0 {
		if c.curChunkRem > math.MaxInt64 {
			return &meta.TooMuchDataError{}
		}
		if _, err := c.reader.Seek(int64(c.curChunkRem), io.SeekCurrent); err != nil {
			return err
		}
		if c.curChunkRem >= c.remainingSize {
			c.remainingSize = 0
		} else {
			c.remainingSize -= c.curChunkRem
		}
		c.curChunkRem = 0
	}
	if err := c.correctPosition(c.curChunkSize); err != nil {
		return err
	}
	c.curChunkSize = 0
	return nil
}

func (c *iffChunks64) correctPosition(chunkSize uint64) error {
	if chunkSize%2 == 0 || c.remainingSize < 1 {
		return nil
	}
	var pad [1]byte
	if _, err := io.ReadFull(c.reader, pad[:]); err != nil {
		return err
	}
	paddingSize := uint64(1)
	if pad[0] != 0 && c.remainingSize > 4 {
		var nextFourcc [4]byte
		nextFourcc[0] = pad[0]
		if _, err := io.ReadFull(c.reader, nextFourcc[1:]); err != nil {
			return err
		}
		var seekBack int64
		if validFourCC(nextFourcc) {
			paddingSize = 0
			seekBack = -4
		} else {
			seekBack = -3
		}
		if _, err := c.reader.Seek(seekBack, io.SeekCurrent); err != nil {
			return err
		}
	}
	if paddingSize >= c.remainingSize {
		c.remainingSize = 0
	} else {
		c.remainingSize -= paddingSize
	}
	return nil
}

func (c *iffChunks64) next(mode meta.ParsingMode) (*iffChunk64, error) {
	if err := c.skip(); err != nil {
		return nil, err
	}
	if c.remainingSize < iffChunkHeader64Size {
		return nil, nil
	}
	startPos := c.totalSize - c.remainingSize
	var fourcc [4]byte
	if _, err := io.ReadFull(c.reader, fourcc[:]); err != nil {
		return nil, err
	}
	if !validFourCC(fourcc) {
		c.remainingSize = 0
		if mode == meta.ParsingModeStrict {
			return nil, &meta.SizeMismatchError{}
		}
		return nil, nil
	}
	var sizeBuf [8]byte
	if _, err := io.ReadFull(c.reader, sizeBuf[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint64(sizeBuf[:])
	c.remainingSize -= iffChunkHeader64Size
	if size > c.remainingSize {
		c.remainingSize = 0
		if mode == meta.ParsingModeStrict {
			return nil, &meta.SizeMismatchError{}
		}
		return nil, nil
	}
	c.curChunkSize = size
	c.curChunkRem = size
	return &iffChunk64{
		parent: c,
		fourcc: fourcc,
		start:  startPos,
		size:   size,
	}, nil
}

func (ch *iffChunk64) Read(p []byte) (int, error) {
	if ch.parent.curChunkRem == 0 {
		return 0, io.EOF
	}
	if uint64(len(p)) > ch.parent.curChunkRem {
		p = p[:ch.parent.curChunkRem]
	}
	n, err := ch.parent.reader.Read(p)
	un := uint64(n) // #nosec G115 -- n >= 0 from io.Reader
	ch.parent.curChunkRem -= un
	ch.parent.remainingSize -= un
	return n, err
}

func (ch *iffChunk64) readExact(p []byte) error {
	_, err := io.ReadFull(ch, p)
	return err
}

func (ch *iffChunk64) readU8() (uint8, error) {
	var b [1]byte
	if err := ch.readExact(b[:]); err != nil {
		return 0, err
	}
	return b[0], nil
}

func (ch *iffChunk64) readU16() (uint16, error) {
	var b [2]byte
	if err := ch.readExact(b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(b[:]), nil
}

func (ch *iffChunk64) readU32() (uint32, error) {
	var b [4]byte
	if err := ch.readExact(b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b[:]), nil
}

func (ch *iffChunk64) readBytes(size uint64) ([]byte, error) {
	if size > math.MaxInt {
		return nil, &meta.TooMuchDataError{}
	}
	buf, err := util.TryByteSlice(int(size))
	if err != nil {
		return nil, err
	}
	if err := ch.readExact(buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (ch *iffChunk64) readString(size uint64) (string, error) {
	b, err := ch.readBytes(size)
	if err != nil {
		return "", err
	}
	return util.Utf8Decode(b)
}

func (ch *iffChunk64) Seek(offset int64, whence int) (int64, error) {
	if whence != io.SeekCurrent {
		return 0, errors.New("iffChunk64: only io.SeekCurrent is supported")
	}
	pos, err := ch.parent.reader.Seek(offset, io.SeekCurrent)
	if err != nil {
		return pos, err
	}
	if offset >= 0 {
		u := uint64(offset) // #nosec G115 -- guarded by offset >= 0
		if u >= ch.parent.curChunkRem {
			ch.parent.curChunkRem = 0
		} else {
			ch.parent.curChunkRem -= u
		}
		if u >= ch.parent.remainingSize {
			ch.parent.remainingSize = 0
		} else {
			ch.parent.remainingSize -= u
		}
	} else {
		u := uint64(-offset) // #nosec G115 -- guarded by offset < 0
		ch.parent.curChunkRem += u
		ch.parent.remainingSize += u
	}
	return pos, nil
}

func (ch *iffChunk64) subChunks() *iffChunks64 {
	return newIffChunks64(ch, ch.parent.curChunkRem)
}

func (ch *iffChunk64) id3Chunk(parseOptions meta.ParseOptions) (*id3v2.Id3v2Tag, error) {
	raw, err := ch.readBytes(ch.size)
	if err != nil {
		return nil, err
	}
	if len(raw) < 10 {
		if parseOptions.ParsingMode == meta.ParsingModeStrict {
			return nil, &meta.FakeTagError{}
		}
		return nil, nil
	}
	r := bytes.NewReader(raw)
	header, err := id3v2.ParseId3v2Header(r, parseOptions)
	if err != nil {
		return nil, err
	}
	return id3v2.ParseId3v2Tag(r, header, parseOptions)
}

// --- DFF reader ---

func verifyDff(reader io.Reader) (uint64, error) {
	var id [16]byte
	if _, err := io.ReadFull(reader, id[:]); err != nil {
		return 0, err
	}
	if string(id[:4]) != "FRM8" || string(id[12:16]) != "DSD " {
		return 0, &meta.UnknownFormatError{}
	}
	return binary.BigEndian.Uint64(id[4:12]), nil
}

// DffFileReadFrom reads a DFF (DSDIFF) file from reader.
func DffFileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*DffFile, error) {
	f, err := dffFileReadFrom(reader, parseOptions)
	if err != nil {
		var fpe *meta.FileParseError
		if errors.As(err, &fpe) {
			return nil, fpe
		}
		return nil, &meta.FileParseError{FileType: meta.FileTypeDff, Source: err}
	}
	return f, nil
}

type dffAudioDataInfo struct {
	isDst     bool
	dataSize  uint64
	numFrames uint32
}

func dffFileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*DffFile, error) {
	streamLen, err := verifyDff(reader)
	if err != nil {
		return nil, err
	}
	totalFileLen, err := util.StreamLen(reader)
	if err != nil {
		return nil, err
	}
	var fileLen uint64
	if totalFileLen > dffFirstChunkLen {
		fileLen = totalFileLen - dffFirstChunkLen
	}

	textChunks := NewDffTextTag()
	var id3v2Tag *id3v2.Id3v2Tag
	props := DffProperties{CompressionType: DffCompressionNone}
	var audioInfo *dffAudioDataInfo

	chunks := newIffChunks64(reader, fileLen)
	for {
		chunk, err := chunks.next(parseOptions.ParsingMode)
		if err != nil {
			return nil, err
		}
		if chunk == nil {
			break
		}
		switch string(chunk.fourcc[:]) {
		case "PROP":
			if parseOptions.ReadProperties {
				if err := dffParsePropChunk(chunk, &props, parseOptions.ParsingMode); err != nil {
					return nil, err
				}
			}
		case "DSD ":
			if parseOptions.ReadProperties {
				audioInfo = &dffAudioDataInfo{
					isDst:    false,
					dataSize: chunk.size,
				}
			}
		case "DST ":
			if parseOptions.ReadProperties {
				info, err := dffParseDstChunk(chunk, parseOptions.ParsingMode)
				if err != nil {
					return nil, err
				}
				audioInfo = &info
			}
		case "ID3 ", "id3 ":
			if parseOptions.ReadTags {
				tag, err := chunk.id3Chunk(parseOptions)
				if err != nil {
					return nil, &meta.TagParseError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err}
				}
				if tag == nil {
					continue
				}
				if id3v2Tag != nil {
					for _, frame := range tag.Frames.Frames() {
						id3v2Tag.Frames.Insert(frame)
					}
					continue
				}
				id3v2Tag = tag
			}
		case "COMT":
			if parseOptions.ReadTags && len(textChunks.Comments) == 0 {
				if err := dffParseComments(chunk, &textChunks.Comments, parseOptions); err != nil {
					return nil, &meta.TagParseError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}
				}
			}
		case "DIIN":
			if parseOptions.ReadTags && (textChunks.ArtistVal.IsNone() || textChunks.TitleVal.IsNone()) {
				if err := dffParseMasterInfo(textChunks, chunk, parseOptions.ParsingMode); err != nil {
					return nil, &meta.TagParseError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}
				}
			}
		}
	}

	if parseOptions.ReadProperties {
		if audioInfo == nil {
			return nil, &DffParseError{Message: "file contains no sound data"}
		}
		dffReadProperties(streamLen, *audioInfo, &props)
	}

	out := &DffFile{Properties: props}
	if !textChunks.IsEmpty() {
		out.TextChunks = meta.Some(textChunks)
	}
	if id3v2Tag != nil {
		out.ID3v2 = meta.Some(id3v2Tag)
	}
	return out, nil
}

func dffReadProperties(streamLen uint64, info dffAudioDataInfo, props *DffProperties) {
	audioDataSize := info.dataSize
	if !info.isDst {
		if props.Channels > 0 {
			props.SampleCount = util.SaturatingMul(info.dataSize, 8) / uint64(props.Channels)
		}
	} else {
		props.SampleCount = util.SaturatingMul(uint64(info.numFrames), uint64(props.SampleRate)) / dffDstFixedFPS
	}

	if props.SampleRate > 0 && props.SampleCount > 0 {
		durationMs := util.DivRound(util.SaturatingMul(props.SampleCount, 1000), uint64(props.SampleRate))
		props.Duration = util.DurationFromMillis(durationMs)

		if durationMs > 0 {
			props.OverallBitrate = uint32(util.SaturatingMul(streamLen, 8) / durationMs) // #nosec G115 -- mirrors Rust `as u32` cast
		}
		// (u128(audioDataSize) * 8 * u128(sampleRate) / u128(sampleCount) / 1000) as u32
		num := new(big.Int).SetUint64(audioDataSize)
		num.Mul(num, big.NewInt(8))
		num.Mul(num, new(big.Int).SetUint64(uint64(props.SampleRate)))
		num.Quo(num, new(big.Int).SetUint64(props.SampleCount))
		num.Quo(num, big.NewInt(1000))
		props.AudioBitrate = uint32(num.Uint64()) // #nosec G115 -- mirrors Rust `as u32` cast
	}
}

func dffParsePropChunk(chunk *iffChunk64, props *DffProperties, mode meta.ParsingMode) error {
	var propType [4]byte
	if err := chunk.readExact(propType[:]); err != nil {
		return err
	}
	if string(propType[:]) != "SND " {
		return nil
	}
	sub := chunk.subChunks()
	for {
		sc, err := sub.next(mode)
		if err != nil {
			return err
		}
		if sc == nil {
			break
		}
		switch string(sc.fourcc[:]) {
		case "FS  ":
			sr, err := sc.readU32()
			if err != nil {
				return err
			}
			props.SampleRate = sr
		case "CHNL":
			ch, err := sc.readU16()
			if err != nil {
				return err
			}
			props.Channels = ch
		case "CMPR":
			var code [4]byte
			if err := sc.readExact(code[:]); err != nil {
				return err
			}
			switch string(code[:]) {
			case "DSD ":
				props.CompressionType = DffCompressionNone
			case "DST ":
				props.CompressionType = DffCompressionDst
			default:
				count, err := sc.readU8()
				if err != nil {
					return err
				}
				name, err := sc.readString(uint64(count))
				if err != nil {
					return err
				}
				props.CompressionType = DffCompressionOther(code, name)
			}
		case "LSCO":
			cfg, err := sc.readU16()
			if err != nil {
				return err
			}
			props.ChannelMask = meta.ChannelMaskFromDffLoudspeakerConfig(cfg)
		}
	}
	return nil
}

func dffParseDstChunk(chunk *iffChunk64, mode meta.ParsingMode) (dffAudioDataInfo, error) {
	var dataSize uint64
	var numFrames uint32
	hasFrames := false

	sub := chunk.subChunks()
	for {
		sc, err := sub.next(mode)
		if err != nil {
			return dffAudioDataInfo{}, err
		}
		if sc == nil {
			break
		}
		switch string(sc.fourcc[:]) {
		case "FRTE":
			nf, err := sc.readU32()
			if err != nil {
				return dffAudioDataInfo{}, err
			}
			fps, err := sc.readU16()
			if err != nil {
				return dffAudioDataInfo{}, err
			}
			if mode == meta.ParsingModeStrict && fps != dffDstFixedFPS {
				return dffAudioDataInfo{}, &DffParseError{Message: "file contains invalid framerate"}
			}
			numFrames = nf
			hasFrames = true
		case "DSTF":
			if math.MaxUint64-dataSize < sc.size {
				dataSize = math.MaxUint64
			} else {
				dataSize += sc.size
			}
		}
	}
	if !hasFrames && mode == meta.ParsingModeStrict {
		return dffAudioDataInfo{}, &DffParseError{Message: "file does not specify a framerate"}
	}
	return dffAudioDataInfo{
		isDst:     true,
		dataSize:  dataSize,
		numFrames: numFrames,
	}, nil
}

func dffParseComments(chunk *iffChunk64, comments *[]DffComment, parseOptions meta.ParseOptions) error {
	numComments, err := chunk.readU16()
	if err != nil {
		return &DffTextChunksParseError{Source: err}
	}
	for i := range int(numComments) {
		year, err := chunk.readU16()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		month, err := chunk.readU8()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		day, err := chunk.readU8()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		hour, err := chunk.readU8()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		minute, err := chunk.readU8()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		ts := meta.Timestamp{
			Year:   year,
			Hour:   meta.Some(hour),
			Minute: meta.Some(minute),
		}
		if month > 0 {
			ts.Month = meta.Some(month)
		}
		if day > 0 {
			ts.Day = meta.Some(day)
		}

		ty, err := chunk.readU16()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		ref, err := chunk.readU16()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		var cty DffCommentType
		switch ty {
		case DffCommentKindGeneral:
			cty = DffCommentGeneral()
		case DffCommentKindChannel:
			cty = DffCommentChannel(ref)
		case DffCommentKindSoundSource:
			cty = DffCommentSoundSource(SoundSourceReference(ref))
		case DffCommentKindFileHistory:
			cty = DffCommentFileHistory(FileHistoryReference(ref))
		default:
			cty = DffCommentOther(ty, ref)
		}

		count, err := chunk.readU32()
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		text, err := chunk.readString(uint64(count))
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		*comments = append(*comments, DffComment{
			Timestamp: ts,
			Type:      cty,
			Text:      text,
		})

		if count%2 != 0 && i+1 < int(numComments) {
			pad, err := chunk.readU8()
			if err != nil {
				return &DffTextChunksParseError{Source: err}
			}
			if pad != 0 {
				if parseOptions.ParsingMode == meta.ParsingModeStrict {
					return &DffTextChunksParseError{Message: "`COMT` chunk has invalid padding"}
				}
				return nil
			}
		}
	}
	return nil
}

func dffParseMasterInfo(textChunks *DffTextTag, chunk *iffChunk64, mode meta.ParsingMode) error {
	sub := chunk.subChunks()
	for {
		sc, err := sub.next(mode)
		if err != nil {
			return &DffTextChunksParseError{Source: err}
		}
		if sc == nil {
			break
		}
		switch string(sc.fourcc[:]) {
		case "DIAR":
			if textChunks.ArtistVal.IsNone() {
				count, err := sc.readU32()
				if err != nil {
					return &DffTextChunksParseError{Source: err}
				}
				s, err := sc.readString(uint64(count))
				if err != nil {
					return &DffTextChunksParseError{Source: err}
				}
				textChunks.ArtistVal = meta.Some(s)
			}
		case "DITI":
			if textChunks.TitleVal.IsNone() {
				count, err := sc.readU32()
				if err != nil {
					return &DffTextChunksParseError{Source: err}
				}
				s, err := sc.readString(uint64(count))
				if err != nil {
					return &DffTextChunksParseError{Source: err}
				}
				textChunks.TitleVal = meta.Some(s)
			}
		}
	}
	return nil
}

// --- DFF writer ---

func dffWriteTag(file meta.FileLike, tag *meta.Tag, writeOptions meta.WriteOptions) error {
	switch tag.TagType() {
	case meta.TagTypeDffText:
		return dffWriteTextChunks(file, dffTextFromGeneric(tag), writeOptions)
	case meta.TagTypeID3v2:
		return dffWriteId3v2(file, tag, writeOptions)
	default:
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.UnsupportedTagError{}}
	}
}

func dffEncodeComt(comments []DffComment) ([]byte, error) {
	if len(comments) == 0 {
		return nil, nil
	}
	if len(comments) > math.MaxUint16 {
		return nil, &meta.TooMuchDataError{}
	}
	var buf bytes.Buffer
	buf.WriteString("COMT")
	buf.Write(make([]byte, 8)) // placeholder for 64-bit size
	var u16 [2]byte
	var u32 [4]byte
	binary.BigEndian.PutUint16(u16[:], uint16(len(comments))) // #nosec G115 -- guarded by len(comments) <= math.MaxUint16 above
	buf.Write(u16[:])

	for _, c := range comments {
		binary.BigEndian.PutUint16(u16[:], c.Timestamp.Year)
		buf.Write(u16[:])
		month, _ := c.Timestamp.Month.Get()
		day, _ := c.Timestamp.Day.Get()
		hour, _ := c.Timestamp.Hour.Get()
		minute, _ := c.Timestamp.Minute.Get()
		buf.Write([]byte{month, day, hour, minute})

		ty := c.Type.Kind
		ref := c.Type.Reference
		if ty == DffCommentKindGeneral {
			ref = 0
		}
		binary.BigEndian.PutUint16(u16[:], ty)
		buf.Write(u16[:])
		binary.BigEndian.PutUint16(u16[:], ref)
		buf.Write(u16[:])

		if len(c.Text) > math.MaxUint32 {
			return nil, &meta.TooMuchDataError{}
		}
		count := uint32(len(c.Text)) // #nosec G115 -- guarded by len(c.Text) <= math.MaxUint32 above
		binary.BigEndian.PutUint32(u32[:], count)
		buf.Write(u32[:])
		buf.WriteString(c.Text)
		if count%2 != 0 {
			buf.WriteByte(0)
		}
	}

	out := buf.Bytes()
	payloadSize := uint64(len(out) - iffChunkHeader64Size) // #nosec G115 -- out has 12-byte header plus >= 2-byte count, so len(out) >= iffChunkHeader64Size
	binary.BigEndian.PutUint64(out[4:12], payloadSize)
	return out, nil
}

func dffEncodeMasterInfoItems(artist, title meta.Option[string]) ([]byte, error) {
	writeStrChunk := func(id string, value string, buf *bytes.Buffer) error {
		if len(value) > math.MaxUint32 {
			return &meta.TooMuchDataError{}
		}
		count := uint32(len(value)) // #nosec G115 -- guarded by len(value) <= math.MaxUint32 above
		chunkSize := uint64(count) + 4
		buf.WriteString(id)
		var sz [8]byte
		binary.BigEndian.PutUint64(sz[:], chunkSize)
		buf.Write(sz[:])
		var cnt [4]byte
		binary.BigEndian.PutUint32(cnt[:], count)
		buf.Write(cnt[:])
		buf.WriteString(value)
		if len(value)%2 != 0 {
			buf.WriteByte(0)
		}
		return nil
	}

	var buf bytes.Buffer
	if a, ok := artist.Get(); ok {
		if err := writeStrChunk("DIAR", a, &buf); err != nil {
			return nil, err
		}
	}
	if t, ok := title.Get(); ok {
		if err := writeStrChunk("DITI", t, &buf); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

type dffByteRange struct {
	start uint64
	end   uint64
}

type dffMasterInfoChunk struct {
	rng    dffByteRange
	length uint64
	padded bool
}

type dffExistingChunks struct {
	streamLen        uint64
	ranges           []dffByteRange
	audioDataEnd     uint64
	masterInfoChunks []dffMasterInfoChunk
}

func dffFindExistingChunks(file meta.FileLike, parseOptions meta.ParseOptions) (dffExistingChunks, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return dffExistingChunks{}, err
	}
	var existing dffExistingChunks
	streamLen, err := verifyDff(file)
	if err != nil {
		return dffExistingChunks{}, err
	}
	existing.streamLen = streamLen

	totalLen, err := util.StreamLen(file)
	if err != nil {
		return dffExistingChunks{}, err
	}
	var fileLen uint64
	if totalLen > dffFirstChunkLen {
		fileLen = totalLen - dffFirstChunkLen
	}
	var chunksLen uint64
	if existing.streamLen > 4 {
		chunksLen = existing.streamLen - 4
	}
	if chunksLen > fileLen {
		chunksLen = fileLen
	}

	foundAudio := false
	chunks := newIffChunks64(file, chunksLen)
	for {
		chunk, err := chunks.next(parseOptions.ParsingMode)
		if err != nil {
			return dffExistingChunks{}, err
		}
		if chunk == nil {
			break
		}
		switch string(chunk.fourcc[:]) {
		case "COMT":
			start := dffFirstChunkLen + chunk.start
			if err := chunks.skip(); err != nil {
				return dffExistingChunks{}, err
			}
			existing.ranges = append(existing.ranges, dffByteRange{
				start: start,
				end:   dffFirstChunkLen + chunks.streamPosition(),
			})
		case "DIIN":
			diinStart := dffFirstChunkLen + chunk.start
			diinPayloadStart := diinStart + iffChunkHeader64Size
			chunkLen := chunk.size

			sub := chunk.subChunks()
			for {
				sc, err := sub.next(parseOptions.ParsingMode)
				if err != nil {
					return dffExistingChunks{}, err
				}
				if sc == nil {
					break
				}
				if string(sc.fourcc[:]) == "DIAR" || string(sc.fourcc[:]) == "DITI" {
					s := diinPayloadStart + sc.start
					if err := sub.skip(); err != nil {
						return dffExistingChunks{}, err
					}
					existing.ranges = append(existing.ranges, dffByteRange{
						start: s,
						end:   diinPayloadStart + sub.streamPosition(),
					})
				}
			}
			if err := chunks.skip(); err != nil {
				return dffExistingChunks{}, err
			}
			diinEnd := dffFirstChunkLen + chunks.streamPosition()
			unpaddedEnd := diinPayloadStart + chunkLen
			existing.masterInfoChunks = append(existing.masterInfoChunks, dffMasterInfoChunk{
				rng:    dffByteRange{start: diinStart, end: diinEnd},
				length: chunkLen,
				padded: diinEnd > unpaddedEnd,
			})
		case "DSD ", "DST ":
			foundAudio = true
			if err := chunks.skip(); err != nil {
				return dffExistingChunks{}, err
			}
			existing.audioDataEnd = dffFirstChunkLen + chunks.streamPosition()
		}
	}
	if !foundAudio {
		return dffExistingChunks{}, &DffParseError{Message: "file doesn't contain any audio data"}
	}
	return existing, nil
}

func dffWriteTextChunks(file meta.FileLike, tag *DffTextTag, writeOptions meta.WriteOptions) error {
	existing, err := dffFindExistingChunks(file, writeOptions.ParseOptions)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: err}}
	}

	comtChunk, err := dffEncodeComt(tag.Comments)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.TagEncodingError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}}
	}
	masterInfoChunks, err := dffEncodeMasterInfoItems(tag.ArtistVal, tag.TitleVal)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.TagEncodingError{TagType: meta.TagTypeDffText, HasTagType: true, Source: err}}
	}

	var bytesRemoved, bytesAdded uint64

	sort.Slice(existing.ranges, func(i, j int) bool { return existing.ranges[i].start < existing.ranges[j].start })
	for i := len(existing.ranges) - 1; i >= 0; i-- {
		r := existing.ranges[i]
		rlen := r.end - r.start
		bytesRemoved += rlen

		if r.end <= existing.audioDataEnd {
			existing.audioDataEnd -= rlen
		}
		for j := range existing.masterInfoChunks {
			diin := &existing.masterInfoChunks[j]
			if r.end <= diin.rng.start {
				diin.rng.start -= rlen
				diin.rng.end -= rlen
			} else if r.start >= diin.rng.start && r.end <= diin.rng.end {
				diin.rng.end -= rlen
				if rlen >= diin.length {
					diin.length = 0
				} else {
					diin.length -= rlen
				}
			}
		}
		if err := meta.Splice(file, r.start, r.end, nil); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}

	hasExistingDiin := len(existing.masterInfoChunks) > 0

	for idx := len(existing.masterInfoChunks) - 1; idx >= 0; idx-- {
		diin := existing.masterInfoChunks[idx]
		var itemsToInsert []byte
		if idx == 0 {
			itemsToInsert = masterInfoChunks
		}

		if diin.length == 0 && len(itemsToInsert) == 0 {
			dlen := diin.rng.end - diin.rng.start
			bytesRemoved += dlen
			if diin.rng.end <= existing.audioDataEnd {
				existing.audioDataEnd -= dlen
			}
			if err := meta.Splice(file, diin.rng.start, diin.rng.end, nil); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			continue
		}

		newLen := diin.length + uint64(len(itemsToInsert))
		needsPad := newLen%2 != 0

		if diin.padded && !needsPad {
			padStart := diin.rng.end - 1
			if err := meta.Splice(file, padStart, diin.rng.end, nil); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			bytesRemoved++
			if diin.rng.end <= existing.audioDataEnd {
				existing.audioDataEnd--
			}
		} else if !diin.padded && needsPad {
			if err := meta.Splice(file, diin.rng.end, diin.rng.end, []byte{0}); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			bytesAdded++
			if diin.rng.end <= existing.audioDataEnd {
				existing.audioDataEnd++
			}
		}

		if len(itemsToInsert) > 0 {
			diinPayloadStart := diin.rng.start + iffChunkHeader64Size
			if err := meta.Splice(file, diinPayloadStart, diinPayloadStart, itemsToInsert); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			bytesAdded += uint64(len(itemsToInsert))
			if diinPayloadStart <= existing.audioDataEnd {
				existing.audioDataEnd += uint64(len(itemsToInsert))
			}
		}

		var lenBytes [8]byte
		binary.BigEndian.PutUint64(lenBytes[:], newLen)
		if err := meta.Splice(file, diin.rng.start+4, diin.rng.start+iffChunkHeader64Size, lenBytes[:]); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}

	if !hasExistingDiin && len(masterInfoChunks) > 0 {
		var diinChunk bytes.Buffer
		diinChunk.WriteString("DIIN")
		var sz [8]byte
		binary.BigEndian.PutUint64(sz[:], uint64(len(masterInfoChunks)))
		diinChunk.Write(sz[:])
		diinChunk.Write(masterInfoChunks)
		b := diinChunk.Bytes()
		bytesAdded += uint64(len(b))
		if err := meta.Splice(file, existing.audioDataEnd, existing.audioDataEnd, b); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}

	if len(comtChunk) > 0 {
		bytesAdded += uint64(len(comtChunk))
		if err := meta.Splice(file, existing.audioDataEnd, existing.audioDataEnd, comtChunk); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}

	var baseLen uint64
	if existing.streamLen > bytesRemoved {
		baseLen = existing.streamLen - bytesRemoved
	}
	if math.MaxUint64-baseLen < bytesAdded {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.TooMuchDataError{}}
	}
	newStreamLen := baseLen + bytesAdded
	var slBytes [8]byte
	binary.BigEndian.PutUint64(slBytes[:], newStreamLen)
	if err := meta.Splice(file, 4, iffChunkHeader64Size, slBytes[:]); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}
	return nil
}

// --- ID3v2-in-DFF chunk writer (64-bit BE chunk header) ---

func dffWriteId3v2(file meta.FileLike, tag *meta.Tag, writeOptions meta.WriteOptions) error {
	var body []byte
	if !tag.IsEmpty() {
		var err error
		body, err = id3v2.Id3v2Serialize(tag, writeOptions)
		if err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.TagEncodingError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err}}
		}
	}
	return dffWriteId3v2Chunk(file, body, writeOptions)
}

func dffEncodeId3v2Chunk(tag []byte, writeOptions meta.WriteOptions) []byte {
	name := "id3 "
	if writeOptions.UppercaseId3v2Chunk {
		name = "ID3 "
	}
	pad := len(tag) % 2
	out := make([]byte, iffChunkHeader64Size+len(tag)+pad)
	copy(out[:4], name)
	binary.BigEndian.PutUint64(out[4:12], uint64(len(tag)))
	copy(out[12:], tag)
	return out
}

func dffWriteId3v2Chunk(file meta.FileLike, tag []byte, writeOptions meta.WriteOptions) error {
	var tagChunkSize uint64
	if len(tag) > 0 {
		pad := uint64(len(tag) % 2)
		tagChunkSize = uint64(len(tag)) + iffChunkHeader64Size + pad
	}

	fileLen, err := util.StreamLen(file)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}

	outer := newIffChunks64(file, fileLen)
	firstChunk, err := outer.next(writeOptions.ParseOptions.ParsingMode)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: err}}
	}
	if firstChunk == nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: &meta.UnknownFormatError{}}}
	}
	if math.MaxUint64-firstChunk.size < iffChunkHeader64Size {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: &meta.SizeMismatchError{}}}
	}
	streamLen := firstChunk.size + iffChunkHeader64Size
	if fileLen < streamLen {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: &meta.SizeMismatchError{}}}
	}

	if _, err := file.Seek(dffFirstChunkLen, io.SeekStart); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}
	var scanLen uint64
	if streamLen > dffFirstChunkLen {
		scanLen = streamLen - dffFirstChunkLen
	}
	var existing *dffByteRange
	inner := newIffChunks64(file, scanLen)
	for {
		ch, err := inner.next(writeOptions.ParseOptions.ParsingMode)
		if err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: err}}
		}
		if ch == nil {
			break
		}
		if string(ch.fourcc[:]) == "ID3 " || string(ch.fourcc[:]) == "id3 " {
			start := ch.start + dffFirstChunkLen
			if err := inner.skip(); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: &meta.FileParseError{FileType: meta.FileTypeDff, Source: err}}
			}
			end := inner.streamPosition() + dffFirstChunkLen
			existing = &dffByteRange{start: start, end: end}
			break
		}
	}

	if existing != nil {
		existingLen := existing.end - existing.start
		if existing.end == streamLen && fileLen == streamLen {
			updatedStreamLen := streamLen - existingLen + tagChunkSize
			updatedChunkSize := updatedStreamLen - iffChunkHeader64Size

			if len(tag) == 0 {
				if err := file.Truncate(int64(existing.start)); err != nil { // #nosec G115 -- valid file offset
					return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
				}
			} else {
				if _, err := file.Seek(int64(existing.start), io.SeekStart); err != nil { // #nosec G115 -- valid file offset
					return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
				}
				if _, err := file.Write(dffEncodeId3v2Chunk(tag, writeOptions)); err != nil {
					return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
				}
				if existingLen > tagChunkSize {
					rem := existingLen - tagChunkSize
					if err := file.Truncate(int64(existing.end - rem)); err != nil { // #nosec G115 -- valid file offset
						return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
					}
				}
			}
			if _, err := file.Seek(4, io.SeekStart); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			var sz [8]byte
			binary.BigEndian.PutUint64(sz[:], updatedChunkSize)
			if _, err := file.Write(sz[:]); err != nil {
				return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
			}
			return nil
		}
	} else if len(tag) == 0 {
		return nil
	}

	insertPos := streamLen
	if existing != nil {
		insertPos -= existing.end - existing.start
	}
	updatedChunkSize := insertPos + tagChunkSize - iffChunkHeader64Size

	if existing != nil {
		if err := meta.Splice(file, existing.start, existing.end, nil); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}
	if len(tag) > 0 {
		chunkBytes := dffEncodeId3v2Chunk(tag, writeOptions)
		if err := meta.Splice(file, insertPos, insertPos, chunkBytes); err != nil {
			return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
		}
	}
	if _, err := file.Seek(4, io.SeekStart); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}
	var sz [8]byte
	binary.BigEndian.PutUint64(sz[:], updatedChunkSize)
	if _, err := file.Write(sz[:]); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDff, Source: err}
	}
	return nil
}

func init() {
	meta.RegisterFormatReader(meta.FileTypeDff, func(rs io.ReadSeeker, opts meta.ParseOptions) (*meta.TaggedFile, error) {
		f, err := DffFileReadFrom(rs, opts)
		if err != nil {
			return nil, err
		}
		return f.TaggedFile(), nil
	})
	meta.RegisterConcreteTagWriter(meta.FileTypeDff, meta.TagTypeID3v2, func(file *meta.VerifiedFile, tag any, writeOptions meta.WriteOptions) error {
		return dffWriteId3v2Chunk(file.File(), tag.([]byte), writeOptions)
	})
	meta.RegisterFormatWriter(meta.FileTypeDff, func(file *meta.VerifiedFile, tag *meta.Tag, writeOptions meta.WriteOptions) error {
		switch tag.TagType() {
		case meta.TagTypeDffText, meta.TagTypeID3v2:
			return dffWriteTag(file.File(), tag, writeOptions)
		}
		return &meta.FileEncodingError{Source: &meta.UnsupportedTagError{}}
	})
	meta.RegisterTagDumper(meta.TagTypeDffText, func(tag *meta.Tag, writer io.Writer, writeOptions meta.WriteOptions) error {
		return dffTextFromGeneric(tag).DumpTo(writer, writeOptions)
	})
}
