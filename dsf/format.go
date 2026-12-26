package dsf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/subframe7536/lofty-go/id3v2"
	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/util"
)

// --- DSF ---

// DsfFormatId is the audio encoding format of a DSF file (Rust `FormatId`).
//
// Rust models this as `DsdRaw = 0 | Other(u32)`. Here the value is the raw
// format ID: [DsfFormatIdDsdRaw] (0) is uncompressed DSD audio, any other
// value is Rust's `Other(value)`; see [DsfFormatId.Other].
type DsfFormatId uint32

// DsfFormatIdDsdRaw is uncompressed DSD audio. It is the zero value, like
// Rust's `#[default]`.
const DsfFormatIdDsdRaw DsfFormatId = 0

// Other returns the raw ID and true if the format is not [DsfFormatIdDsdRaw]
// (Rust `FormatId::Other`).
func (f DsfFormatId) Other() (uint32, bool) { return uint32(f), f != DsfFormatIdDsdRaw }

// DsfProperties are the audio properties of a DSF file.
type DsfProperties struct {
	FormatId       DsfFormatId
	Duration       time.Duration
	OverallBitrate uint32
	AudioBitrate   uint32
	SampleRate     uint32
	BitDepth       uint8
	Channels       uint8
	ChannelMask    meta.Option[meta.ChannelMask]
	SampleCount    uint64
	BlockSize      uint32
}

// FileProperties converts to generic [FileProperties].
func (p DsfProperties) FileProperties() meta.FileProperties {
	channelMask := p.ChannelMask
	if m, ok := channelMask.Get(); ok && m == 0 {
		channelMask = meta.None[meta.ChannelMask]()
	}
	return meta.NewFileProperties(
		p.Duration,
		meta.Some(p.OverallBitrate),
		meta.Some(p.AudioBitrate),
		meta.Some(p.SampleRate),
		meta.Some(p.BitDepth),
		meta.Some(p.Channels),
		channelMask,
	)
}

// DsfFile is a DSD Storage Facility file.
type DsfFile struct {
	Properties DsfProperties
	ID3v2      meta.Option[*id3v2.Id3v2Tag]
}

// dsfError builds a DSF parse error, mirroring Rust `DsfParseError`.
func dsfError(source error) error {
	return &meta.FileParseError{FileType: meta.FileTypeDsf, Source: source}
}

// dsfChunk is a DSF chunk header (Rust `DsfChunk`).
type dsfChunk struct {
	id   [4]byte
	size uint64
}

// readDsfChunk mirrors Rust `read_chunk`: sizes include the 12-byte ID+size
// prefix, so anything smaller is a size mismatch.
func readDsfChunk(r io.Reader) (dsfChunk, error) {
	var c dsfChunk
	if _, err := io.ReadFull(r, c.id[:]); err != nil {
		return c, err
	}
	if err := binary.Read(r, binary.LittleEndian, &c.size); err != nil {
		return c, err
	}
	if c.size < 12 {
		return c, &meta.SizeMismatchError{}
	}
	return c, nil
}

// dsdChunk is the "DSD " header chunk (Rust `DsdChunk`). A zero
// metadataPtr means there is no tag.
type dsdChunk struct {
	totalFileSize uint64
	metadataPtr   uint64
}

// readDsdChunk mirrors Rust `DsdChunk::read` (including `verify_dsf`).
func readDsdChunk(r io.Reader) (dsdChunk, error) {
	var d dsdChunk
	c, err := readDsfChunk(r)
	if err != nil {
		return d, err
	}
	if string(c.id[:]) != "DSD " {
		return d, errors.New(`file missing "DSD " chunk`)
	}
	if c.size != 28 {
		return d, errors.New(`file has invalid "DSD " chunk size`)
	}
	var fields [2]uint64
	if err := binary.Read(r, binary.LittleEndian, &fields); err != nil {
		return d, err
	}
	d.totalFileSize, d.metadataPtr = fields[0], fields[1]
	return d, nil
}

// readDsfProperties mirrors Rust `dsf::properties::read_properties`: the
// fmt chunk is validated field by field in on-disk order.
func readDsfProperties(r io.Reader, totalFileSize uint64, p *DsfProperties) error {
	c, err := readDsfChunk(r)
	if err != nil {
		return err
	}
	if string(c.id[:]) != "fmt " {
		return fmt.Errorf("expected fmt chunk, found: %s", util.EscapeASCII(c.id[:]))
	}
	if c.size != 52 {
		return fmt.Errorf("expected fmt chunk size of 52, found: %d", c.size)
	}
	u32 := func() (uint32, error) {
		var v uint32
		return v, binary.Read(r, binary.LittleEndian, &v)
	}
	version, err := u32()
	if err != nil {
		return err
	}
	if version != 1 {
		return fmt.Errorf("unsupported format version: %d", version)
	}
	formatID, err := u32()
	if err != nil {
		return err
	}
	p.FormatId = DsfFormatId(formatID)
	channelType, err := u32()
	if err != nil {
		return err
	}
	if channelType > math.MaxUint8 {
		return fmt.Errorf("unsupported channel type: %d", channelType)
	}
	mask := meta.ChannelMaskFromDsfChannelType(uint8(channelType))
	if mask.IsNone() {
		return fmt.Errorf("unsupported channel type: %d", channelType)
	}
	p.ChannelMask = mask
	channels, err := u32()
	if err != nil {
		return err
	}
	if channels < 1 || channels > 6 {
		return fmt.Errorf("unsupported channel count: %d", channels)
	}
	p.Channels = uint8(channels)
	if p.SampleRate, err = u32(); err != nil {
		return err
	}
	bitDepth, err := u32()
	if err != nil {
		return err
	}
	p.BitDepth = uint8(bitDepth) // #nosec G115 -- mirrors Rust `as u8` cast; truncation is intentional parity
	// Rust truncates bit_depth to u8 before the bitrate calculation
	p.AudioBitrate = uint32(util.DivRound(uint64(p.Channels)*uint64(p.SampleRate)*uint64(p.BitDepth), 1000)) // #nosec G115 -- mirrors Rust `as u32` cast; truncation is intentional parity
	if err := binary.Read(r, binary.LittleEndian, &p.SampleCount); err != nil {
		return err
	}
	if p.BlockSize, err = u32(); err != nil {
		return err
	}
	if _, err := u32(); err != nil { // reserved
		return err
	}

	if p.SampleRate == 0 || p.SampleCount == 0 {
		return nil
	}
	// Rust: (u128(sample_count) * 1000).div_round(u128(sample_rate))
	millis := util.MulDivRound(p.SampleCount, 1000, uint64(p.SampleRate))
	p.Duration = util.DurationFromMillis(millis)
	if millis > 0 {
		// Rust uses the declared total_file_size, not the actual stream length
		p.OverallBitrate = uint32(util.DivRound(util.SaturatingMul(totalFileSize, 8), millis)) // #nosec G115 -- mirrors Rust `as u32` cast; truncation is intentional parity
	}
	return nil
}

// DsfFileReadFrom reads a [DsfFile] from a reader.
func DsfFileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*DsfFile, error) {
	var file DsfFile
	start, err := reader.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, dsfError(err)
	}
	streamEnd, err := reader.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, dsfError(err)
	}
	streamLen := uint64(streamEnd - start) // #nosec G115 -- stream end position is always >= the current in-stream position
	if _, err := reader.Seek(start, io.SeekStart); err != nil {
		return nil, dsfError(err)
	}

	dsd, err := readDsdChunk(reader)
	if err != nil {
		return nil, dsfError(err)
	}

	if parseOptions.ReadProperties {
		if err := readDsfProperties(reader, dsd.totalFileSize, &file.Properties); err != nil {
			return nil, dsfError(err)
		}
	}

	// ID3v2 tag at the metadata pointer (usually EOF). Rust seeks there and
	// runs find_id3v2; a pointer at/after EOF simply finds no tag.
	if parseOptions.ReadTags && dsd.metadataPtr > 0 && dsd.metadataPtr < streamLen {
		if _, err := reader.Seek(start+int64(dsd.metadataPtr), io.SeekStart); err != nil { // #nosec G115 -- metadataPtr < streamLen is checked above and streamLen derives from an int64 position, so it fits in int64
			return nil, dsfError(err)
		}
		located, err := id3v2.LocateId3v2(reader, true, parseOptions)
		if err != nil {
			return nil, dsfError(&meta.TagParseError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err})
		}
		if located != nil {
			tag, err := located.Parse(parseOptions)
			if err != nil {
				return nil, dsfError(&meta.TagParseError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err})
			}
			file.ID3v2 = meta.Some(tag)
		}
	}
	return &file, nil
}

// FileType implements AudioFile.
func (f *DsfFile) FileType() meta.FileType { return meta.FileTypeDsf }

// GetProperties implements AudioFile.
func (f *DsfFile) GetProperties() *meta.FileProperties {
	fp := f.Properties.FileProperties()
	return &fp
}

// ContainsTag implements AudioFile.
func (f *DsfFile) ContainsTag() bool { return f.ID3v2.IsSome() }

// ContainsTagType implements AudioFile.
func (f *DsfFile) ContainsTagType(t meta.TagType) bool {
	return t == meta.TagTypeID3v2 && f.ID3v2.IsSome()
}

// TaggedFile converts to a [TaggedFile].
func (f *DsfFile) TaggedFile() *meta.TaggedFile {
	var tags []*meta.Tag
	if t, ok := f.ID3v2.Get(); ok {
		tags = append(tags, t.Tag())
	}
	return meta.NewTaggedFile(meta.FileTypeDsf, tags, *f.GetProperties())
}

// SavePath implements AudioFile.
func (f *DsfFile) SavePath(path string, wo meta.WriteOptions) error {
	return meta.SaveToPath(path, f, wo)
}

// TagTypes implements AudioFile.
func (f *DsfFile) TagTypes() []meta.TagType {
	return meta.PresentTagTypes(f.ContainsTagType, meta.TagTypeID3v2)
}

// Conflicts implements AudioFile.
func (f *DsfFile) Conflicts() [][2]meta.TagType { return nil }

// SaveFile implements AudioFile.
func (f *DsfFile) SaveFile(file meta.FileLike, wo meta.WriteOptions) error {
	if t, ok := f.ID3v2.Get(); ok {
		return t.SaveTo(file, wo)
	}
	return nil
}

// RemoveFromPath implements AudioFile.
func (f *DsfFile) RemoveFromPath(path string, t meta.TagType) error {
	return meta.RemoveTagFromPath(path, t)
}

// dsfWriteId3v2 writes an ID3v2 tag at the DSF metadata offset (EOF).
func dsfWriteId3v2(file meta.FileLike, tag *meta.Tag, writeOptions meta.WriteOptions) error {
	var encoded []byte
	if !tag.IsEmpty() {
		var err error
		encoded, err = id3v2.Id3v2Serialize(tag, writeOptions)
		if err != nil {
			return &meta.FileEncodingError{Source: &meta.TagEncodingError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err}}
		}
	}
	return dsfWriteId3v2Chunk(file, encoded)
}

// validateDsfLayout checks the replacement range before changing the header or audio.
func validateDsfLayout(file meta.FileLike, d dsdChunk, end uint64) error {
	if d.totalFileSize != end || end < 92 {
		return &meta.SizeMismatchError{}
	}
	if _, err := file.Seek(28, io.SeekStart); err != nil {
		return err
	}
	format, err := readDsfChunk(file)
	if err != nil {
		return err
	}
	if string(format.id[:]) != "fmt " || format.size != 52 {
		return &meta.SizeMismatchError{}
	}
	if _, err := file.Seek(80, io.SeekStart); err != nil {
		return err
	}
	data, err := readDsfChunk(file)
	if err != nil {
		return err
	}
	if string(data.id[:]) != "data" || data.size > end-80 {
		return &meta.SizeMismatchError{}
	}
	if d.metadataPtr == 0 {
		return nil
	}
	if d.metadataPtr < 80+data.size || d.metadataPtr >= end || d.metadataPtr > math.MaxInt64 {
		return &meta.SizeMismatchError{}
	}
	if _, err := file.Seek(int64(d.metadataPtr), io.SeekStart); err != nil {
		return err
	}
	header, err := id3v2.ParseId3v2HeaderRaw(file)
	if err != nil {
		return err
	}
	size := 10 + uint64(header.Size)
	if header.Flags.Footer {
		size += 10
	}
	if size > end-d.metadataPtr {
		return &meta.SizeMismatchError{}
	}
	return nil
}

func dsfWriteId3v2Chunk(file meta.FileLike, encoded []byte) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	dsd, err := readDsdChunk(file)
	if err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDsf, Source: dsfError(err)}
	}
	totalFileSize, metadataPtr := dsd.totalFileSize, dsd.metadataPtr

	end, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if end < 0 {
		return &meta.FileEncodingError{Source: errors.New("negative file length")}
	}
	if err := validateDsfLayout(file, dsd, uint64(end)); err != nil {
		return &meta.FileEncodingError{FileType: meta.FileTypeDsf, Source: err}
	}
	encLen := uint64(len(encoded))
	var newTotalFileSize, newMetadataPtr uint64
	if metadataPtr > 0 {
		if len(encoded) == 0 {
			// Drop the pointer and shrink the size
			newTotalFileSize = metadataPtr
			newMetadataPtr = 0
		} else {
			if metadataPtr > math.MaxUint64-encLen {
				return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
			}
			newTotalFileSize = metadataPtr + encLen
			newMetadataPtr = metadataPtr
		}
	} else {
		if len(encoded) == 0 {
			// No tag to overwrite, nothing to do
			return nil
		}
		if totalFileSize > math.MaxUint64-encLen {
			return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
		}
		newTotalFileSize = totalFileSize + encLen
		newMetadataPtr = totalFileSize
	}
	if newTotalFileSize > math.MaxInt64 {
		return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
	}
	if _, err := file.Seek(12, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	var fb [16]byte
	binary.LittleEndian.PutUint64(fb[:], newTotalFileSize)
	binary.LittleEndian.PutUint64(fb[8:], newMetadataPtr)
	if _, err := file.Write(fb[:]); err != nil {
		return &meta.FileEncodingError{Source: err}
	}

	if newMetadataPtr == 0 {
		if err := file.Truncate(int64(newTotalFileSize)); err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		return nil
	}
	if err := meta.Splice(file, newMetadataPtr, uint64(end), encoded); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	return nil
}

func init() {
	meta.RegisterFormatReader(meta.FileTypeDsf, func(rs io.ReadSeeker, opts meta.ParseOptions) (*meta.TaggedFile, error) {
		f, err := DsfFileReadFrom(rs, opts)
		if err != nil {
			return nil, err
		}
		return f.TaggedFile(), nil
	})

	meta.RegisterFormatWriter(meta.FileTypeDsf, func(file *meta.VerifiedFile, tag *meta.Tag, writeOptions meta.WriteOptions) error {
		if tag.TagType() != meta.TagTypeID3v2 {
			return &meta.FileEncodingError{Source: &meta.UnsupportedTagError{}}
		}
		return dsfWriteId3v2(file.File(), tag, writeOptions)
	})
	meta.RegisterConcreteTagWriter(meta.FileTypeDsf, meta.TagTypeID3v2, func(file *meta.VerifiedFile, tag any, writeOptions meta.WriteOptions) error {
		return dsfWriteId3v2Chunk(file.File(), tag.([]byte))
	})
}
