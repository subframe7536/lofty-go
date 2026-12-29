package aac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"time"

	"github.com/subframe7536/lofty-go/id3v1"
	"github.com/subframe7536/lofty-go/id3v2"
	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/util"
)

// --- AAC ---

// AacProperties are the audio properties of an ADTS AAC file.
type AacProperties struct {
	Version         MpegVersion
	AudioObjectType AudioObjectType
	Duration        time.Duration
	OverallBitrate  uint32
	AudioBitrate    uint32
	SampleRate      uint32
	Channels        uint8
	ChannelMask     meta.Option[meta.ChannelMask]
	Copyrighted     bool
	Original        bool
}

// FileProperties converts to generic [FileProperties].
func (p AacProperties) FileProperties() meta.FileProperties {
	return meta.NewFileProperties(
		p.Duration,
		meta.Some(p.OverallBitrate),
		meta.Some(p.AudioBitrate),
		meta.Some(p.SampleRate),
		meta.None[uint8](),
		meta.Some(p.Channels),
		p.ChannelMask,
	)
}

// AacFile is an ADTS AAC file.
type AacFile struct {
	Properties AacProperties
	ID3v1      meta.Option[*id3v1.Id3v1Tag]
	ID3v2      meta.Option[*id3v2.Id3v2Tag]
}

var aacSampleRates = [16]uint32{
	96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050,
	16000, 12000, 11025, 8000, 7350, 0, 0, 0,
}

// adtsHeader is a parsed ADTS frame header (Rust `ADTSHeader`).
type adtsHeader struct {
	version    MpegVersion
	objectType AudioObjectType
	sampleRate uint32
	channels   uint8
	copyright  bool
	original   bool
	length     uint16
	samples    uint64
	bytes      [7]byte
}

// readAdtsHeader reads the fixed seven bytes. The caller advances by frame length.
func readAdtsHeader(reader io.ReadSeeker, parseMode meta.ParsingMode) (*adtsHeader, error) {
	var h adtsHeader
	if _, err := io.ReadFull(reader, h.bytes[:]); err != nil {
		return nil, err
	}
	b := h.bytes
	if b[0] != 0xff || b[1]&0xf6 != 0xf0 {
		return nil, nil
	}
	if (b[1]>>3)&1 == 0 {
		h.version = MpegVersion4
	} else {
		h.version = MpegVersion2
	}

	h.objectType = AudioObjectType(((b[2] >> 6) & 0b11) + 1)
	sfIdx := (b[2] >> 2) & 0b1111
	if aacSampleRates[sfIdx] == 0 {
		if parseMode != meta.ParsingModeStrict {
			return nil, nil
		}
		return nil, errors.New("file contains an invalid sample frequency index")
	}
	h.sampleRate = aacSampleRates[sfIdx]
	h.channels = ((b[2] & 1) << 2) | ((b[3] >> 6) & 0b11)
	h.original = (b[3]>>5)&1 == 1
	h.copyright = (b[3]>>3)&1 == 1
	h.length = uint16(b[3]&0b11)<<11 | uint16(b[4])<<3 | uint16(b[5])>>5
	// The length includes the header, so anything shorter cannot be a frame.
	headerLen := uint16(7)
	if b[1]&1 == 0 {
		headerLen = 9 + 2*uint16(b[6]&3)
	}
	if h.length < headerLen {
		if parseMode == meta.ParsingModeStrict {
			return nil, errors.New("file contains a frame shorter than its header")
		}
		return nil, nil
	}
	// Each raw_data_block carries 1024 samples per channel.
	h.samples = 1024 * (1 + uint64(b[6]&3))
	return &h, nil
}

// Ignore the CRC, private, originality and home flags when comparing the
// stream configuration of adjacent frames.
const adtsHeaderMask = 0xfffefdc0

// Require the next sync to agree, or an exact match with the audio boundary.
func findNextFrame(reader io.ReadSeeker, parseMode meta.ParsingMode, audioEnd int64) (*adtsHeader, int64, error) {
	pos, err := reader.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, err
	}
	for {
		abs, ok, err := aacSearchFrameSync(reader, pos, audioEnd)
		if err != nil {
			return nil, 0, err
		}
		if !ok || audioEnd-abs < 7 {
			return nil, 0, nil
		}
		if _, err := reader.Seek(abs, io.SeekStart); err != nil {
			return nil, 0, err
		}
		h, err := readAdtsHeader(reader, parseMode)
		if err != nil {
			return nil, 0, err
		}
		if h == nil {
			// Undersized frame (non-strict): resume the sync search right
			// after its 7-byte header, like Rust's `pos = stream_position()`.
			pos = abs + 7
			continue
		}
		if int64(h.length) > audioEnd-abs {
			if parseMode == meta.ParsingModeStrict {
				return nil, 0, io.ErrUnexpectedEOF
			}
			pos = abs + 1
			continue
		}
		next := abs + int64(h.length)
		if next == audioEnd {
			return h, next, nil
		}
		if audioEnd-next < 4 {
			return nil, 0, nil
		}
		var nb [4]byte
		if _, err := reader.Seek(next, io.SeekStart); err != nil {
			return nil, 0, err
		}
		if _, err := io.ReadFull(reader, nb[:]); err != nil {
			return nil, 0, err
		}
		if binary.BigEndian.Uint32(nb[:])&adtsHeaderMask == binary.BigEndian.Uint32(h.bytes[:4])&adtsHeaderMask {
			return h, next, nil
		}
		pos = abs + 1
	}
}

// AacFileReadFrom reads an [AacFile] from a reader.
func AacFileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*AacFile, error) {
	f, err := aacFileReadFrom(reader, parseOptions)
	if err != nil {
		return nil, meta.WithFileType(err, meta.FileTypeAac)
	}
	return f, nil
}

func aacFileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*AacFile, error) {
	var file AacFile

	// Skip any invalid padding
	startPos, err := reader.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	firstNonZero, foundNonZero, err := util.ChunkedScan(reader, 0, -1, func(window []byte) int {
		for i, b := range window {
			if b != 0 {
				return i
			}
		}
		return -1
	})
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	if !foundNonZero {
		return nil, &meta.FileParseError{Source: io.ErrUnexpectedEOF}
	}
	pos := startPos + firstNonZero
	streamEnd, err := reader.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	audioEnd := streamEnd
	if _, err := reader.Seek(pos, io.SeekStart); err != nil {
		return nil, &meta.FileParseError{Source: err}
	}

	var headerBuf [4]byte
	for {
		if _, err := io.ReadFull(reader, headerBuf[:]); err != nil {
			break
		}
		if bytes.Equal(headerBuf[:3], []byte("ID3")) {
			// Seek back to read the tag in full
			if _, err := reader.Seek(-4, io.SeekCurrent); err != nil {
				return nil, &meta.FileParseError{Source: err}
			}
			// Rust `Id3v2Header::parse`: errors are fatal in every mode
			header, err := id3v2.ParseId3v2Header(reader, parseOptions)
			if err != nil {
				return nil, &meta.FileParseError{Source: &meta.TagParseError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err}}
			}
			if int64(header.FullTagSize()) > streamEnd-pos {
				return nil, &meta.FileParseError{Source: &meta.SizeMismatchError{}}
			}
			pos += int64(header.FullTagSize())

			if parseOptions.ReadTags {
				t, err := id3v2.ParseId3v2Tag(reader, header, parseOptions)
				if err != nil {
					return nil, &meta.FileParseError{Source: &meta.TagParseError{TagType: meta.TagTypeID3v2, HasTagType: true, Source: err}}
				}
				if existing, ok := file.ID3v2.Get(); ok {
					// Duplicate tags have their frames appended (issue #87).
					for _, fr := range t.Frames.Frames() {
						existing.Frames.Insert(fr)
					}
				} else {
					file.ID3v2 = meta.Some(t)
				}
			} else if _, err := reader.Seek(int64(header.ContentSize()), io.SeekCurrent); err != nil {
				// Rust leaves the content unskipped here and relies on frame
				// validation to step over it; skipping it is equivalent
				// without risking a false sync inside the tag.
				return nil, &meta.FileParseError{Source: err}
			}

			if header.Flags.Footer {
				if _, err := reader.Seek(10, io.SeekCurrent); err != nil {
					return nil, &meta.FileParseError{Source: err}
				}
			}
			continue
		}

		break
	}

	// Rust's aac reader only searches for ID3v1 at the end — there is no
	// APE scan (and no -32 seek) in `aac/read.rs`.
	if t, tagStart, _, foundI, err := id3v1.FindId3v1(reader, parseOptions.ReadTags, parseOptions.ParsingMode); err != nil {
		return nil, &meta.FileParseError{Source: &meta.TagParseError{TagType: meta.TagTypeID3v1, HasTagType: true, Source: err}}
	} else if foundI {
		audioEnd = tagStart
		if parseOptions.ReadTags {
			file.ID3v1 = meta.Some(t)
		}
	}

	// A sync pattern alone can occur in unrelated data. Validate the
	// first frame even when the caller only wants tags.
	if _, err := reader.Seek(pos, io.SeekStart); err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	firstHeader, next, err := findNextFrame(reader, parseOptions.ParsingMode, audioEnd)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	if firstHeader == nil {
		return nil, &meta.FileParseError{Source: errors.New("file contains an invalid frame")}
	}
	if parseOptions.ReadProperties {
		// Walk known frame boundaries directly. Do not scan the payload for sync
		// bytes or use the rounded bitrate of a VBR frame to estimate its duration.
		samples := firstHeader.samples
		audioBytes := uint64(firstHeader.length)
		for audioEnd-next >= 7 {
			if _, err := reader.Seek(next, io.SeekStart); err != nil {
				return nil, &meta.FileParseError{Source: err}
			}
			h, err := readAdtsHeader(reader, parseOptions.ParsingMode)
			if err != nil {
				return nil, &meta.FileParseError{Source: err}
			}
			if h == nil || binary.BigEndian.Uint32(h.bytes[:4])&adtsHeaderMask != binary.BigEndian.Uint32(firstHeader.bytes[:4])&adtsHeaderMask {
				break
			}
			if int64(h.length) > audioEnd-next {
				if parseOptions.ParsingMode == meta.ParsingModeStrict {
					return nil, &meta.FileParseError{Source: io.ErrUnexpectedEOF}
				}
				break
			}
			audioBytes += uint64(h.length)
			samples += h.samples
			next += int64(h.length)
		}
		p := &file.Properties
		p.Version = firstHeader.version
		p.AudioObjectType = firstHeader.objectType
		p.SampleRate = firstHeader.sampleRate
		p.Channels = util.AACChannelCount(firstHeader.channels)
		p.ChannelMask = meta.ChannelMaskFromMp4Channels(firstHeader.channels)
		p.Copyrighted = firstHeader.copyright
		p.Original = firstHeader.original
		rate := uint64(p.SampleRate)
		p.Duration = util.DurationFromMillis(util.MulDivRound(samples, 1000, rate))
		bitrate := func(size uint64) uint32 {
			return uint32(min(util.MulDivRound(size, 8*rate, samples*1000), math.MaxUint32))
		}
		p.AudioBitrate = bitrate(audioBytes)
		p.OverallBitrate = bitrate(uint64(streamEnd - startPos)) // #nosec G115 -- a complete frame lies within this range
	}
	return &file, nil
}

// ADTS uses a 12-bit sync word and two zero layer bits.
func aacSearchFrameSync(reader io.ReadSeeker, pos, end int64) (int64, bool, error) {
	if end-pos < 7 {
		return 0, false, nil
	}
	if _, err := reader.Seek(pos, io.SeekStart); err != nil {
		return 0, false, err
	}
	offset, found, err := util.ChunkedScan(reader, 1, end-pos, func(window []byte) int {
		for i := 0; i+1 < len(window); i++ {
			if window[i] == 0xff && window[i+1]&0xf6 == 0xf0 {
				return i
			}
		}
		return -1
	})
	return pos + offset, found, err
}

// FileType implements AudioFile.
func (f *AacFile) FileType() meta.FileType { return meta.FileTypeAac }

// GetProperties implements AudioFile.
func (f *AacFile) GetProperties() *meta.FileProperties {
	fp := f.Properties.FileProperties()
	return &fp
}

// ContainsTag implements AudioFile.
func (f *AacFile) ContainsTag() bool { return f.ID3v1.IsSome() || f.ID3v2.IsSome() }

// ContainsTagType implements AudioFile.
func (f *AacFile) ContainsTagType(t meta.TagType) bool {
	switch t {
	case meta.TagTypeID3v1:
		return f.ID3v1.IsSome()
	case meta.TagTypeID3v2:
		return f.ID3v2.IsSome()
	}
	return false
}

// TaggedFile converts to a [TaggedFile].
func (f *AacFile) TaggedFile() *meta.TaggedFile {
	var tags []*meta.Tag
	if t, ok := f.ID3v2.Get(); ok {
		tags = append(tags, t.Tag())
	}
	if t, ok := f.ID3v1.Get(); ok {
		tags = append(tags, t.Tag())
	}
	return meta.NewTaggedFile(meta.FileTypeAac, tags, *f.GetProperties())
}

// SavePath implements AudioFile.
func (f *AacFile) SavePath(path string, wo meta.WriteOptions) error {
	return meta.SaveToPath(path, f, wo)
}

// TagTypes implements AudioFile.
func (f *AacFile) TagTypes() []meta.TagType {
	return meta.PresentTagTypes(f.ContainsTagType, meta.TagTypeID3v2, meta.TagTypeID3v1)
}

// Conflicts implements AudioFile.
func (f *AacFile) Conflicts() [][2]meta.TagType { return nil }

// SaveFile implements AudioFile.
func (f *AacFile) SaveFile(file meta.FileLike, wo meta.WriteOptions) error {
	if t, ok := f.ID3v2.Get(); ok {
		if err := t.SaveTo(file, wo); err != nil {
			return err
		}
	}
	if t, ok := f.ID3v1.Get(); ok {
		return t.SaveTo(file, wo)
	}
	return nil
}

// RemoveFromPath implements AudioFile.
func (f *AacFile) RemoveFromPath(path string, t meta.TagType) error {
	return meta.RemoveTagFromPath(path, t)
}

func init() {
	meta.RegisterFormatReader(meta.FileTypeAac, func(rs io.ReadSeeker, opts meta.ParseOptions) (*meta.TaggedFile, error) {
		f, err := AacFileReadFrom(rs, opts)
		if err != nil {
			return nil, err
		}
		return f.TaggedFile(), nil
	})

	meta.RegisterFormatWriter(meta.FileTypeAac, func(file *meta.VerifiedFile, tag *meta.Tag, writeOptions meta.WriteOptions) error {
		switch tag.TagType() {
		case meta.TagTypeID3v2:
			return id3v2.WriteId3v2(file.File(), tag, writeOptions)
		case meta.TagTypeID3v1:
			return id3v1.WriteId3v1(file.File(), id3v1.Id3v1TagFromTag(tag), writeOptions)
		}
		return &meta.FileEncodingError{Source: &meta.UnsupportedTagError{}}
	})
}
