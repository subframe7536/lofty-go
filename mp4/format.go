package mp4

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/bits"
	"time"

	"github.com/subframe7536/lofty-go/id3v1"
	meta "github.com/subframe7536/lofty-go/internal/meta"
	"github.com/subframe7536/lofty-go/internal/util"
)

// Mp4ParseError is returned when an MP4 file fails to parse.
type Mp4ParseError struct {
	Message string
	Source  error
}

func (e *Mp4ParseError) Error() string {
	if e.Message != "" {
		return "MP4: " + e.Message
	}
	return "failed to parse MP4 file"
}
func (e *Mp4ParseError) Unwrap() error { return e.Source }

// Mp4Codec is the codec of an MP4 audio stream.
type Mp4Codec string

// MP4 codec identifiers.
const (
	Mp4CodecNone Mp4Codec = ""
	Mp4CodecAAC  Mp4Codec = "AAC"
	Mp4CodecALAC Mp4Codec = "ALAC"
	Mp4CodecMP3  Mp4Codec = "MP3"
	Mp4CodecFLAC Mp4Codec = "FLAC"
)

// Mp4Properties are the audio properties of an MP4 file.
type Mp4Properties struct {
	Duration       time.Duration
	OverallBitrate meta.Option[uint32]
	AudioBitrate   meta.Option[uint32]
	SampleRate     meta.Option[uint32]
	BitDepth       meta.Option[uint8]
	Channels       meta.Option[uint8]
	Codec          Mp4Codec
	// IsDrmProtected reports whether the stream is FairPlay-protected.
	IsDrmProtected bool
	// ExtendedAudioObjectType is the AudioObjectType from the esds descriptor's
	// AudioSpecificConfig, when present.
	ExtendedAudioObjectType meta.Option[AudioObjectType]
	// Ftyp is the file's major brand from the ftyp atom.
	Ftyp string
}

// AudioObjectType is an MPEG-4 Part 3 audio object type.
type AudioObjectType = meta.AudioObjectType

const (
	AudioObjectTypeNull                                         = meta.AudioObjectTypeNull
	AudioObjectTypeAacMain                                      = meta.AudioObjectTypeAacMain
	AudioObjectTypeAacLowComplexity                             = meta.AudioObjectTypeAacLowComplexity
	AudioObjectTypeAacScalableSampleRate                        = meta.AudioObjectTypeAacScalableSampleRate
	AudioObjectTypeAacLongTermPrediction                        = meta.AudioObjectTypeAacLongTermPrediction
	AudioObjectTypeSpectralBandReplication                      = meta.AudioObjectTypeSpectralBandReplication
	AudioObjectTypeAACScalable                                  = meta.AudioObjectTypeAACScalable
	AudioObjectTypeTwinVQ                                       = meta.AudioObjectTypeTwinVQ
	AudioObjectTypeCodeExcitedLinearPrediction                  = meta.AudioObjectTypeCodeExcitedLinearPrediction
	AudioObjectTypeHarmonicVectorExcitationCoding               = meta.AudioObjectTypeHarmonicVectorExcitationCoding
	AudioObjectTypeTextToSpeechtInterface                       = meta.AudioObjectTypeTextToSpeechtInterface
	AudioObjectTypeMainSynthetic                                = meta.AudioObjectTypeMainSynthetic
	AudioObjectTypeWavetableSynthesis                           = meta.AudioObjectTypeWavetableSynthesis
	AudioObjectTypeGeneralMIDI                                  = meta.AudioObjectTypeGeneralMIDI
	AudioObjectTypeAlgorithmicSynthesis                         = meta.AudioObjectTypeAlgorithmicSynthesis
	AudioObjectTypeErrorResilientAacLowComplexity               = meta.AudioObjectTypeErrorResilientAacLowComplexity
	AudioObjectTypeErrorResilientAacLongTermPrediction          = meta.AudioObjectTypeErrorResilientAacLongTermPrediction
	AudioObjectTypeErrorResilientAacScalable                    = meta.AudioObjectTypeErrorResilientAacScalable
	AudioObjectTypeErrorResilientAacTwinVQ                      = meta.AudioObjectTypeErrorResilientAacTwinVQ
	AudioObjectTypeErrorResilientAacBitSlicedArithmeticCoding   = meta.AudioObjectTypeErrorResilientAacBitSlicedArithmeticCoding
	AudioObjectTypeErrorResilientAacLowDelay                    = meta.AudioObjectTypeErrorResilientAacLowDelay
	AudioObjectTypeErrorResilientCodeExcitedLinearPrediction    = meta.AudioObjectTypeErrorResilientCodeExcitedLinearPrediction
	AudioObjectTypeErrorResilientHarmonicVectorExcitationCoding = meta.AudioObjectTypeErrorResilientHarmonicVectorExcitationCoding
	AudioObjectTypeErrorResilientHarmonicIndividualLinesNoise   = meta.AudioObjectTypeErrorResilientHarmonicIndividualLinesNoise
	AudioObjectTypeErrorResilientParametric                     = meta.AudioObjectTypeErrorResilientParametric
	AudioObjectTypeSinuSoidalCoding                             = meta.AudioObjectTypeSinuSoidalCoding
	AudioObjectTypeParametricStereo                             = meta.AudioObjectTypeParametricStereo
	AudioObjectTypeMpegSurround                                 = meta.AudioObjectTypeMpegSurround
	AudioObjectTypeMpegLayer1                                   = meta.AudioObjectTypeMpegLayer1
	AudioObjectTypeMpegLayer2                                   = meta.AudioObjectTypeMpegLayer2
	AudioObjectTypeMpegLayer3                                   = meta.AudioObjectTypeMpegLayer3
	AudioObjectTypeDirectStreamTransfer                         = meta.AudioObjectTypeDirectStreamTransfer
	AudioObjectTypeAudioLosslessCoding                          = meta.AudioObjectTypeAudioLosslessCoding
	AudioObjectTypeScalableLosslessCoding                       = meta.AudioObjectTypeScalableLosslessCoding
	AudioObjectTypeScalableLosslessCodingNoneCore               = meta.AudioObjectTypeScalableLosslessCodingNoneCore
	AudioObjectTypeErrorResilientAacEnhancedLowDelay            = meta.AudioObjectTypeErrorResilientAacEnhancedLowDelay
	AudioObjectTypeSymbolicMusicRepresentationSimple            = meta.AudioObjectTypeSymbolicMusicRepresentationSimple
	AudioObjectTypeSymbolicMusicRepresentationMain              = meta.AudioObjectTypeSymbolicMusicRepresentationMain
	AudioObjectTypeUnifiedSpeechAudioCoding                     = meta.AudioObjectTypeUnifiedSpeechAudioCoding
	AudioObjectTypeSpatialAudioObjectCoding                     = meta.AudioObjectTypeSpatialAudioObjectCoding
	AudioObjectTypeLowDelayMpegSurround                         = meta.AudioObjectTypeLowDelayMpegSurround
	AudioObjectTypeSpatialAudioObjectCodingDialogueEnhancement  = meta.AudioObjectTypeSpatialAudioObjectCodingDialogueEnhancement
	AudioObjectTypeAudioSync                                    = meta.AudioObjectTypeAudioSync
)

// FileProperties converts to generic [meta.FileProperties].
func (p Mp4Properties) FileProperties() meta.FileProperties {
	return meta.NewFileProperties(
		p.Duration,
		p.OverallBitrate,
		p.AudioBitrate,
		p.SampleRate,
		p.BitDepth,
		p.Channels,
		meta.None[meta.ChannelMask](),
	)
}

// Mp4File is an MP4 audio file.
type Mp4File struct {
	Properties Mp4Properties
	Ilst       meta.Option[*Ilst]
}

// Ftyp returns the file's major brand from the `ftyp` atom (Rust `Mp4File::ftyp`).
func (f *Mp4File) Ftyp() string { return f.Properties.Ftyp }

// mp4BoxHeader is a parsed box header.
type mp4BoxHeader struct {
	name [4]byte
	size uint64 // payload size (excludes header)
	hdr  uint64 // header size
	pos  int64  // payload offset
}

// mp4ReadBox reads a box header at the current position.
func mp4ReadBox(reader io.ReadSeeker) (*mp4BoxHeader, error) {
	return mp4ReadBoxBound(reader, math.MaxUint64, meta.ParsingModeRelaxed)
}

// mp4ReadBoxBound reads a box header with Rust `AtomInfo::read` semantics:
// the ident must contain valid bytes, the size must cover the header, and the
// content must fit within `avail` bytes from the atom's start. Returns
// (nil, nil) for the Rust `Ok(None)` cases — an atom that can't be recovered,
// where parsing should simply stop.
func mp4ReadBoxBound(reader io.ReadSeeker, avail uint64, mode meta.ParsingMode) (*mp4BoxHeader, error) {
	pos, err := reader.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	var hdr [8]byte
	if _, err := io.ReadFull(reader, hdr[:]); err != nil {
		return nil, err
	}
	for _, b := range hdr[4:] {
		if b != 0xA9 && (b < 0x20 || b > 0x7E) {
			// Unrecoverable; seek to end like Rust
			_, _ = reader.Seek(0, io.SeekEnd)
			if mode == meta.ParsingModeStrict {
				return nil, &Mp4ParseError{Message: "atom ident '" + util.EscapeASCII(hdr[4:]) + "' contains invalid characters"}
			}
			return nil, nil
		}
	}
	size := uint64(binary.BigEndian.Uint32(hdr[:4]))
	h := &mp4BoxHeader{hdr: 8, pos: pos + 8}
	copy(h.name[:], hdr[4:])
	// Rust's AtomInfo::read checks `(len - header_len) > reader_size`, where
	// `len` for a size-0 atom is the payload-to-EOF span — the header is
	// effectively subtracted twice. `rustLen` tracks that semantics.
	var rustLen uint64
	switch size {
	case 0:
		// extends to EOF
		end, err := reader.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		payload := uint64(end - h.pos) // #nosec G115 -- the 8-byte header read above succeeded at pos, so EOF end >= h.pos and the difference is non-negative
		if payload < 8 {
			// Rust's `len < header_len` check
			_, _ = reader.Seek(0, io.SeekEnd)
			return nil, &Mp4ParseError{Source: util.NewNotEnoughDataError(8)}
		}
		// Rust's `len` for a size-0 atom is the payload span, and every
		// consumer subtracts the header again (`data_len`, `skip_atom`), so
		// the effective payload is 8 bytes short of the real one.
		size = payload - 8
		rustLen = payload
		if _, err := reader.Seek(h.pos, io.SeekStart); err != nil {
			return nil, err
		}
	case 1:
		var ls [8]byte
		if _, err := io.ReadFull(reader, ls[:]); err != nil {
			return nil, err
		}
		total := binary.BigEndian.Uint64(ls[:])
		h.hdr = 16
		h.pos = pos + 16
		if total < 16 {
			_, _ = reader.Seek(0, io.SeekEnd)
			return nil, &Mp4ParseError{Source: util.NewNotEnoughDataError(8)}
		}
		size = total - 16
		rustLen = total
	default:
		if size < 8 {
			_, _ = reader.Seek(0, io.SeekEnd)
			return nil, &Mp4ParseError{Source: util.NewNotEnoughDataError(8)}
		}
		size -= 8
		rustLen = size + 8
	}
	// `avail` is measured from the atom's start like Rust's `reader_size`,
	// so a payload may overshoot the bound by up to the header size.
	if avail != math.MaxUint64 && rustLen-h.hdr > avail {
		// Content extends past the reader bound.
		skippable := (mode != meta.ParsingModeStrict && h.name == [4]byte{'f', 'r', 'e', 'e'}) || mode == meta.ParsingModeRelaxed
		_, _ = reader.Seek(0, io.SeekEnd)
		if skippable {
			return nil, nil
		}
		return nil, &Mp4ParseError{Source: &meta.SizeMismatchError{}}
	}
	h.size = size
	return h, nil
}

// mp4SkipBox skips past a box.
func mp4SkipBox(reader io.ReadSeeker, h *mp4BoxHeader) error {
	_, err := reader.Seek(h.pos+int64(h.size), io.SeekStart) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	return err
}

// mp4MdatLength rescans the file from `start` for the first `mdat` atom and
// returns its payload length, mirroring Rust's `mdat_length`. Atom header
// errors end the scan (Rust's `while let Ok(Some(atom))`); skip errors
// propagate.
func mp4MdatLength(reader io.ReadSeeker, start, streamEnd int64, mode meta.ParsingMode) (uint64, bool, error) {
	if _, err := reader.Seek(start, io.SeekStart); err != nil {
		return 0, false, err
	}
	for {
		pos, err := reader.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, false, err
		}
		if pos >= streamEnd {
			return 0, false, nil
		}
		h, err := mp4ReadBoxBound(reader, uint64(streamEnd-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil || h == nil {
			return 0, false, nil
		}
		if string(h.name[:]) == "mdat" {
			return h.size, true, nil
		}
		if err := mp4SkipBox(reader, h); err != nil {
			return 0, false, err
		}
	}
}

// offsetReadSeeker wraps a ReadSeeker so position 0 corresponds to the
// absolute offset base: Seeks and reported positions stay file-absolute.
// It lets a buffered moov subtree be walked with the same code as the file.
type offsetReadSeeker struct {
	r    io.ReadSeeker
	base int64
}

func (o *offsetReadSeeker) Read(p []byte) (int, error) { return o.r.Read(p) }

func (o *offsetReadSeeker) Seek(off int64, whence int) (int64, error) {
	if whence == io.SeekStart {
		off -= o.base
	}
	n, err := o.r.Seek(off, whence)
	return n + o.base, err
}

// mp4MetaIsFull reports whether a `meta` atom carries the 4-byte
// version+flags field before its children (Rust `meta_is_full`): if the
// second four bytes of the payload are a known child ident, the `meta` is
// non-full and children start immediately.
func mp4MetaIsFull(reader io.ReadSeeker, h *mp4BoxHeader) (bool, error) {
	var b [8]byte
	if _, err := reader.Seek(h.pos, io.SeekStart); err != nil {
		return false, err
	}
	if _, err := io.ReadFull(reader, b[:]); err != nil {
		return false, err
	}
	_, _ = reader.Seek(h.pos, io.SeekStart)
	switch string(b[4:8]) {
	case "hdlr", "ilst", "mhdr", "ctry", "lang":
		return false, nil
	}
	return true, nil
}

// mp4FindDescendants walks a container box's children looking for a named box.
// (Removed: no longer used after the meta_is_full read-path change.)

// mp4Genres is Rust's `id3::v1::constants::GENRES`, prefixed with an empty
// entry so a 1-based `gnre` index maps directly.
var mp4Genres = func() []string {
	genres := make([]string, 1, len(id3v1.Id3v1Genres)+1)
	return append(genres, id3v1.Id3v1Genres...)
}()

// (mp4BoxPayload removed: superseded by mp4ParseFreeform's ordered parse.)

// Mp4FileReadFrom reads an [Mp4File] from a reader.
func Mp4FileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*Mp4File, error) {
	file, err := mp4FileReadFrom(reader, parseOptions)
	if err != nil {
		return nil, meta.WithFileType(err, meta.FileTypeMp4)
	}
	return file, nil
}

func mp4FileReadFrom(reader io.ReadSeeker, parseOptions meta.ParseOptions) (*Mp4File, error) {
	var file Mp4File
	start, err := reader.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	streamEnd, err := reader.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	fileLen := uint64(streamEnd - start) // #nosec G115 -- streamEnd is the SeekEnd position of the same stream, always >= start
	if _, err := reader.Seek(start, io.SeekStart); err != nil {
		return nil, &meta.FileParseError{Source: err}
	}

	// Top-level walk: the first atom must be `ftyp` (Rust `verify_mp4`).
	first, err := mp4ReadBoxBound(reader, fileLen, parseOptions.ParsingMode)
	if err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	if first == nil || string(first.name[:]) != "ftyp" {
		return nil, &meta.FileParseError{Source: &Mp4ParseError{Source: &meta.UnknownFormatError{}}}
	}
	if first.size < 4 {
		return nil, &meta.FileParseError{Source: util.NewNotEnoughDataError(12)}
	}
	var brand [4]byte
	if _, err := io.ReadFull(reader, brand[:]); err != nil {
		return nil, &meta.FileParseError{Source: &Mp4ParseError{Source: err}}
	}
	bstr, err := util.Utf8DecodeStr(brand[:])
	if err != nil {
		return nil, &meta.FileParseError{Source: &Mp4ParseError{Message: "malformed ftyp major brand"}}
	}
	file.Properties.Ftyp = bstr
	if _, err := reader.Seek(first.pos+int64(first.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		return nil, &meta.FileParseError{Source: err}
	}

	// Find moov. Rust's `Moov::find` uses `while let Ok(Some(atom))`
	// — next() errors just end the scan; skip_atom errors propagate.
	var moov *mp4BoxHeader
	for {
		pos, _ := reader.Seek(0, io.SeekCurrent)
		if pos >= streamEnd {
			break
		}
		h, err := mp4ReadBoxBound(reader, uint64(streamEnd-pos), parseOptions.ParsingMode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil || h == nil {
			break
		}
		if string(h.name[:]) == "moov" {
			moov = h
			// Rust's `Moov::find` stops at the first `moov`.
			break
		}
		if err := mp4SkipBox(reader, h); err != nil {
			return nil, &meta.FileParseError{Source: err}
		}
	}
	if moov == nil {
		return nil, &meta.FileParseError{Source: &Mp4ParseError{Message: `file does not contain a "moov" atom`}}
	}

	// Rust's `read_properties` independently rescans the whole file for the
	// first `mdat` (`mdat_length`), so a `moov` placed before the `mdat` still
	// yields a bitrate estimate.
	var mdatLen meta.Option[uint64]
	if parseOptions.ReadProperties {
		size, ok, err := mp4MdatLength(reader, start, streamEnd, parseOptions.ParsingMode)
		if err != nil {
			return nil, &meta.FileParseError{Source: err}
		}
		if ok {
			mdatLen = meta.Some(size)
		}
	}

	// Walk moov children: trak (props), udta/meta/ilst (tag). Buffer the moov
	// body when it fits the allocation limit so the many small box reads and
	// seeks inside it become memory operations instead of syscalls.
	mr := reader
	if int64(moov.size) > 0 { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		if buf, aerr := util.TryByteSlice(int(moov.size)); aerr == nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions, and TryByteSlice rejects negative/oversized sizes via the allocation limit
			if _, serr := reader.Seek(moov.pos, io.SeekStart); serr == nil {
				if n, rerr := io.ReadFull(reader, buf); rerr == nil || rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
					mr = &offsetReadSeeker{r: bytes.NewReader(buf[:n]), base: moov.pos}
				}
			}
		}
	}
	if _, err := mr.Seek(moov.pos, io.SeekStart); err != nil {
		return nil, &meta.FileParseError{Source: err}
	}
	moovEnd := moov.pos + int64(moov.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	var ilstTag *Ilst
	var traks []movieTrack

	for {
		pos, _ := mr.Seek(0, io.SeekCurrent)
		if pos >= moovEnd {
			break
		}
		h, err := mp4ReadBoxBound(mr, uint64(moovEnd-pos), parseOptions.ParsingMode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil || h == nil {
			break
		}
		boxEnd := h.pos + int64(h.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		switch string(h.name[:]) {
		case "trak":
			// Rust's `Moov::parse` only collects traks when reading properties,
			// and scans every trak for its `mdia` right away (errors propagate),
			// so a malformed later trak fails the parse.
			if parseOptions.ReadProperties {
				var mdia *mp4BoxHeader
				if err := mp4Children(mr, h, parseOptions.ParsingMode, func(c *mp4BoxHeader) bool {
					if string(c.name[:]) == "mdia" {
						mdia = c
						return false
					}
					return true
				}); err != nil {
					return nil, &meta.FileParseError{Source: &Mp4ParseError{Source: err}}
				}
				if mdia != nil {
					traks = append(traks, movieTrack{h, mdia})
				}
			}
		case "udta":
			// Rust's `Moov::parse` only parses udta when reading tags, so tag
			// parse errors surface only in that case.
			if !parseOptions.ReadTags {
				break
			}
			// udta/meta/ilst — Rust `ilst_from_udta` propagates parse
			// errors and merges the atoms of additional `ilst` atoms.
			t, err := mp4WalkUdta(mr, boxEnd, parseOptions)
			if err != nil {
				// Rust: `ilst_from_udta(...).map_err(TagParseError::from)`
				return nil, &meta.FileParseError{Source: &meta.TagParseError{TagType: meta.TagTypeMp4Ilst, HasTagType: true, Source: err}}
			}
			if t == nil {
				break
			}
			if ilstTag == nil {
				ilstTag = t
			} else {
				for _, a := range t.atoms {
					ilstTag.Insert(a)
				}
			}
		}
		if _, err := mr.Seek(boxEnd, io.SeekStart); err != nil {
			return nil, &meta.FileParseError{Source: err}
		}
	}

	if parseOptions.ReadProperties {
		source := fragmentSource{reader, &mp4BoxHeader{pos: start, size: fileLen}, moov}
		if err := mp4ReadProperties(mr, traks, source, fileLen, mdatLen, parseOptions, &file.Properties); err != nil {
			return nil, &meta.FileParseError{Source: err}
		}
	}
	if parseOptions.ReadTags {
		file.Ilst = util.OptionFromPtr(ilstTag)
	}
	return &file, nil
}

// mp4Children calls fn for each child box of container h; fn returning false
// stops. Errors propagate like Rust's `reader.next()?`/`skip_atom?` scans;
// an `Ok(None)`-style atom ends the walk.
func mp4Children(reader io.ReadSeeker, h *mp4BoxHeader, mode meta.ParsingMode, fn func(c *mp4BoxHeader) bool) error {
	end := h.pos + int64(h.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	if _, err := reader.Seek(h.pos, io.SeekStart); err != nil {
		return err
	}
	for {
		pos, _ := reader.Seek(0, io.SeekCurrent)
		if pos >= end {
			return nil
		}
		c, err := mp4ReadBoxBound(reader, uint64(end-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil {
			return err
		}
		if c == nil {
			return nil
		}
		if !fn(c) {
			return nil
		}
		if _, err := reader.Seek(c.pos+int64(c.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			return err
		}
	}
}

type movieTrack struct{ trak, mdia *mp4BoxHeader }

// mp4ReadProperties mirrors Rust's mp4::read_properties: the duration comes
// from the audio track's mdhd, the stream info from its stsd entry, and the
// bitrate from mdat size + stts.
func mp4ReadProperties(reader io.ReadSeeker, traks []movieTrack, source fragmentSource, fileLen uint64, mdatLen meta.Option[uint64], parseOptions meta.ParseOptions, p *Mp4Properties) error {
	var mdhd, minf *mp4BoxHeader
	var audioTrack *mp4BoxHeader
	// Search all traks for the first audio track (hdlr == "soun"). Rust's
	// mdia scan propagates `next()?` errors in all modes.
	for _, track := range traks {
		mdhd, minf = nil, nil
		isAudio := false
		walkErr := mp4Children(reader, track.mdia, parseOptions.ParsingMode, func(c *mp4BoxHeader) bool {
			switch string(c.name[:]) {
			case "mdhd":
				mdhd = c
			case "minf":
				minf = c
			case "hdlr":
				if c.size >= 12 {
					var hb [12]byte
					if _, err := reader.Seek(c.pos, io.SeekStart); err == nil {
						if _, err := io.ReadFull(reader, hb[:]); err == nil && string(hb[8:]) == "soun" {
							isAudio = true
						}
					}
				}
			}
			return true
		})
		if walkErr != nil {
			return &Mp4ParseError{Source: walkErr}
		}
		if isAudio {
			audioTrack = track.trak
			break
		}
	}
	if audioTrack == nil {
		return &Mp4ParseError{Message: "file contains no audio tracks"}
	}
	if mdhd == nil {
		return &Mp4ParseError{Message: `audio track has no "mdhd" atom`}
	}

	// mdhd: fullbox, then timescale + duration (bounded to mdhd box size)
	if _, err := reader.Seek(mdhd.pos, io.SeekStart); err != nil {
		return &Mp4ParseError{Source: err}
	}
	mdhdR := io.LimitReader(reader, int64(mdhd.size)) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	var vb [4]byte
	if _, err := io.ReadFull(mdhdR, vb[:]); err != nil {
		return &Mp4ParseError{Source: err}
	}
	var timescale, duration uint64
	if vb[0] == 1 {
		// v1: 64-bit creation/modification times, then timescale (4) and
		// duration (8) — 28 bytes total.
		var fb [28]byte
		if _, err := io.ReadFull(mdhdR, fb[:]); err != nil {
			return &Mp4ParseError{Source: err}
		}
		timescale = uint64(binary.BigEndian.Uint32(fb[16:]))
		duration = binary.BigEndian.Uint64(fb[20:])
	} else {
		var fb [16]byte
		if _, err := io.ReadFull(mdhdR, fb[:]); err != nil {
			return &Mp4ParseError{Source: err}
		}
		timescale = uint64(binary.BigEndian.Uint32(fb[8:]))
		duration = uint64(binary.BigEndian.Uint32(fb[12:]))
	}
	if timescale > 0 {
		if duration == 0 {
			p.Duration = util.DurationFromMillis(util.MulDivRound(source.duration(audioTrack), 1000, timescale))
		} else {
			p.Duration = util.DurationFromMillis(util.MulDivRound(duration, 1000, timescale))
		}
	}
	if minf == nil {
		return nil
	}

	// minf → stbl → stsd + stts (Rust `Minf::parse` propagates errors)
	var stbl *mp4BoxHeader
	if err := mp4Children(reader, minf, parseOptions.ParsingMode, func(c *mp4BoxHeader) bool {
		if string(c.name[:]) == "stbl" {
			stbl = c
			return false
		}
		return true
	}); err != nil {
		return &Mp4ParseError{Source: err}
	}
	if stbl == nil {
		return nil
	}
	var stsdData []byte
	sttsPresent, sttsSpecifies := false, false
	var cbErr error
	walkErr := mp4Children(reader, stbl, parseOptions.ParsingMode, func(c *mp4BoxHeader) bool {
		switch string(c.name[:]) {
		case "stsd":
			var aerr error
			if stsdData, aerr = util.TryByteSlice(int(c.size)); aerr != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions, and TryByteSlice rejects negative/oversized sizes via the allocation limit
				cbErr = aerr
				return false
			}
			if _, err := reader.Seek(c.pos, io.SeekStart); err != nil {
				cbErr = err
				return false
			}
			if _, err := io.ReadFull(reader, stsdData); err != nil {
				cbErr = err
				return false
			}
		case "stts":
			sttsPresent = true
			// Rust `Stts::parse` reads every entry; a short read errors.
			if c.size < 8 {
				cbErr = io.ErrUnexpectedEOF
				return false
			}
			var fb [8]byte
			if _, err := reader.Seek(c.pos, io.SeekStart); err != nil {
				cbErr = err
				return false
			}
			sttsR := io.LimitReader(reader, int64(c.size)) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			if _, err := io.ReadFull(sttsR, fb[:]); err != nil {
				cbErr = err
				return false
			}
			count := binary.BigEndian.Uint32(fb[4:])
			entryBytes := uint64(count) * 8
			if entryBytes > c.size-8 {
				cbErr = io.ErrUnexpectedEOF
				return false
			}
			entries, aerr := util.TryByteSlice(int(entryBytes)) // #nosec G115 -- entryBytes is validated <= c.size-8 immediately above, and TryByteSlice enforces the allocation limit
			if aerr != nil {
				cbErr = aerr
				return false
			}
			if _, err := io.ReadFull(sttsR, entries); err != nil {
				cbErr = err
				return false
			}
			// stts_specifies_duration = !(len==1 && entries[0].duration==1)
			sttsSpecifies = count != 1 || binary.BigEndian.Uint32(entries[4:8]) != 1
		}
		return true
	})
	if cbErr != nil {
		return &Mp4ParseError{Source: cbErr}
	}
	if walkErr != nil {
		return &Mp4ParseError{Source: walkErr}
	}
	if stsdData == nil {
		return nil
	}
	if err := mp4ParseStsd(stsdData, parseOptions.ParsingMode, p); err != nil {
		return err
	}

	if duration > 0 {
		mdat, found := mdatLen.Get()
		if !found {
			// Rust: `mdat_length` errors in strict mode, warns otherwise
			if parseOptions.ParsingMode == meta.ParsingModeStrict {
				return &Mp4ParseError{Message: "file does not contain an \"mdat\" atom"}
			}
			return nil
		}
		if sttsPresent && sttsSpecifies {
			// Accurate audio bitrate: mdat*8*timescale/duration (bps) → kbps
			p.AudioBitrate = meta.Some(mp4AudioBitrateBps(mdat, timescale, duration) / 1000)
		}
		durationMs := uint64(p.Duration.Milliseconds()) // #nosec G115 -- duration originates from the u64 mdhd duration, so Milliseconds() is non-negative
		if durationMs == 0 {
			return nil
		}
		p.OverallBitrate = meta.Some(uint32(util.SaturatingMul(fileLen, 8) / durationMs)) // #nosec G115 -- mirrors Rust `overall_bitrate as u32` cast in read_properties; truncation is intentional parity
		if v, ok := p.AudioBitrate.Get(); !ok || v == 0 {
			p.AudioBitrate = meta.Some(uint32(util.SaturatingMul(mdat, 8) / durationMs)) // #nosec G115 -- mirrors Rust `(u128::from(mdat_len * 8) / duration_millis) as u32` cast in read_properties; truncation is intentional parity
		}
	}
	return nil
}

// mp4AudioBitrateBps computes `(mdat*8*timescale/duration) as u32` with Rust's
// u128 intermediate: the 99-bit product is divided exactly and the low 32 bits
// of the quotient are kept (matching the truncating `as u32`). duration must be > 0.
func mp4AudioBitrateBps(mdat, timescale, duration uint64) uint32 {
	aHi, aLo := mdat>>61, mdat<<3 // mdat*8 as a 128-bit value
	hi, lo := bits.Mul64(aLo, timescale)
	hi += aHi * timescale // < 2^35, cannot overflow: the product is < 2^99
	r := hi % duration
	q0, _ := bits.Div64(r, lo, duration)
	return uint32(q0) // #nosec G115 -- mirrors Rust `(mdat*8*timescale/duration) as u32` truncating cast of the u128 bitrate quotient; see the function doc
}

var mp4SampleRates = [15]uint32{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350, 0, 0}

// Each descriptor has a one-byte tag and up to four base-128 length bytes.
// Bound child reads to the declared payload, even when siblings follow it.
func mp4Descriptor(parent *io.SectionReader, expected byte) (*io.SectionReader, error) {
	var b [1]byte
	if _, err := io.ReadFull(parent, b[:]); err != nil {
		return nil, err
	}
	if b[0] != expected {
		return nil, nil
	}
	var size int64
	for range 4 {
		if _, err := io.ReadFull(parent, b[:]); err != nil {
			return nil, err
		}
		size = size<<7 | int64(b[0]&127)
		if b[0]&128 == 0 {
			pos, err := parent.Seek(0, io.SeekCurrent)
			if err != nil {
				return nil, err
			}
			if size > parent.Size()-pos {
				return nil, io.ErrUnexpectedEOF
			}
			return io.NewSectionReader(parent, pos, size), nil
		}
	}
	return nil, &Mp4ParseError{Message: "invalid descriptor length"}
}

// mp4ParseStsd parses the stsd payload for channels/rate/bit-depth and
// codec-specific properties, mirroring Rust's read_stsd.
func mp4ParseStsd(stsd []byte, mode meta.ParsingMode, p *Mp4Properties) error {
	r := bytes.NewReader(stsd)
	if _, err := r.Seek(4, io.SeekCurrent); err != nil {
		return &Mp4ParseError{Source: err}
	}
	var cb [4]byte
	if _, err := io.ReadFull(r, cb[:]); err != nil {
		return &Mp4ParseError{Source: err}
	}
	count := binary.BigEndian.Uint32(cb[:])
	for i := uint32(0); i < count; i++ {
		entry, err := mp4ReadBoxBound(r, uint64(r.Len()), mode) // #nosec G115 -- bytes.Reader.Len() is a non-negative int
		if err != nil || entry == nil {
			return &Mp4ParseError{Source: err, Message: "expected sample entry atom"}
		}
		if entry.hdr == 16 {
			return &Mp4ParseError{Message: "extended atoms are not supported in `stsd`"}
		}
		if entry.name == [4]byte{'-', '-', '-', '-'} {
			return &Mp4ParseError{Message: "unexpected freeform atom"}
		}
		format := string(entry.name[:])
		if _, err := r.Seek(8, io.SeekCurrent); err != nil {
			return &Mp4ParseError{Source: err}
		}
		var vb [2]byte
		if _, err := io.ReadFull(r, vb[:]); err != nil {
			return &Mp4ParseError{Source: err}
		}
		stsdVersion := binary.BigEndian.Uint16(vb[:])
		if stsdVersion > 2 {
			return &Mp4ParseError{Message: "unsupported `stsd` version"}
		}
		if _, err := r.Seek(6, io.SeekCurrent); err != nil {
			return &Mp4ParseError{Source: err}
		}
		var ch [2]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return &Mp4ParseError{Source: err}
		}
		p.Channels = meta.Some(uint8(binary.BigEndian.Uint16(ch[:]))) // #nosec G115 -- mirrors Rust `reader.read_u16()? as u8` cast in read_stsd; truncation is intentional parity
		if _, err := r.Seek(6, io.SeekCurrent); err != nil {
			return &Mp4ParseError{Source: err}
		}
		var sb [4]byte
		if _, err := io.ReadFull(r, sb[:]); err != nil {
			return &Mp4ParseError{Source: err}
		}
		p.SampleRate = meta.Some(binary.BigEndian.Uint32(sb[:]) >> 16)
		switch stsdVersion {
		case 1:
			if _, err := r.Seek(16, io.SeekCurrent); err != nil {
				return &Mp4ParseError{Source: err}
			}
		case 2:
			var eb [4]byte
			if _, err := io.ReadFull(r, eb[:]); err != nil {
				return &Mp4ParseError{Source: err}
			}
			if _, err := r.Seek(32+int64(binary.BigEndian.Uint32(eb[:])), io.SeekCurrent); err != nil {
				return &Mp4ParseError{Source: err}
			}
		}
		switch format {
		case "mp4a":
			if err := mp4aProperties(r, mode, p); err != nil {
				return &Mp4ParseError{Source: err}
			}
		case "alac":
			if err := mp4AlacProperties(r, int64(len(stsd)), mode, p); err != nil {
				return &Mp4ParseError{Source: err}
			}
		case "fLaC":
			if err := mp4FlacProperties(r, mode, p); err != nil {
				return &Mp4ParseError{Source: err}
			}
		case "drms":
			p.IsDrmProtected = true
			// Skip the rest of the sample entry. (Rust seeks by
			// `offset - atom.start` bytes from the current position, which
			// overshoots for every real entry; seeking to the entry end is
			// the intended behavior.)
			if _, err := r.Seek(entry.pos+int64(entry.size), io.SeekStart); err != nil { // #nosec G115 -- extended atoms are rejected for stsd sample entries above, so entry.size < 2^32
				return &Mp4ParseError{Source: err}
			}
			continue
		default:
			if _, err := r.Seek(entry.pos+int64(entry.size), io.SeekStart); err != nil { // #nosec G115 -- extended atoms are rejected for stsd sample entries above, so entry.size < 2^32
				return &Mp4ParseError{Source: err}
			}
			continue
		}
		// Only the first stream we can recognize
		break
	}
	return nil
}

// validAudioObjectType reports whether v is an MPEG-4 Part 3 audio object type
// Rust's `AudioObjectType::try_from` accepts (including the gaps at 10, 11 and
// 18).
func validAudioObjectType(v uint8) bool {
	switch {
	case v >= 1 && v <= 9:
		return true
	case v >= 12 && v <= 17:
		return true
	case v >= 19 && v <= 30:
		return true
	case v >= 32 && v <= 46:
		return true
	}
	return false
}

// mp4aProperties parses the esds descriptor inside an mp4a sample entry.
func mp4aProperties(r *bytes.Reader, mode meta.ParsingMode, p *Mp4Properties) error {
	p.Codec = Mp4CodecAAC
	esds, err := mp4ReadBoxBound(r, uint64(r.Len()), mode) // #nosec G115 -- bytes.Reader.Len() is a non-negative int
	if err != nil || esds == nil || string(esds.name[:]) != "esds" {
		// Rust swallows a missing/unexpected esds (`let Ok(Some(esds))`).
		return nil
	}
	box := io.NewSectionReader(r, esds.pos, int64(esds.size)) // #nosec G115 -- bounded by the remaining bytes in r
	var vb [4]byte
	if _, err := io.ReadFull(box, vb[:]); err != nil {
		return err
	}
	if binary.BigEndian.Uint32(vb[:]) != 0 {
		return nil
	}
	es, err := mp4Descriptor(box, 3)
	if err != nil || es == nil {
		return err
	}
	var fields [3]byte
	if _, err := io.ReadFull(es, fields[:]); err != nil {
		return err
	}
	// Optional ES dependencies, URL and OCR identifiers precede the decoder.
	flags := fields[2]
	if flags&0x80 != 0 {
		if _, err := io.ReadFull(es, fields[:2]); err != nil {
			return err
		}
	}
	if flags&0x40 != 0 {
		if _, err := io.ReadFull(es, fields[:1]); err != nil {
			return err
		}
		if _, err := es.Seek(int64(fields[0]), io.SeekCurrent); err != nil {
			return err
		}
	}
	if flags&0x20 != 0 {
		if _, err := io.ReadFull(es, fields[:2]); err != nil {
			return err
		}
	}
	decoder, err := mp4Descriptor(es, 4)
	if err != nil || decoder == nil {
		return err
	}
	var config [13]byte
	if _, err := io.ReadFull(decoder, config[:]); err != nil {
		return err
	}
	codec := config[0]
	switch codec {
	case 0x40, 0x41, 0x66, 0x67, 0x68:
		p.Codec = Mp4CodecAAC
	case 0x69, 0x6B:
		p.Codec = Mp4CodecMP3
	default:
		p.Codec = Mp4CodecNone
	}
	avg := binary.BigEndian.Uint32(config[9:])
	if decoder.Size() > 13 {
		asc, err := mp4Descriptor(decoder, 5)
		if err != nil {
			return err
		}
		if asc != nil {
			if err := readAudioSpecificConfig(asc, p); err != nil {
				return err
			}
		}
	}
	if avg > 0 || p.Duration == 0 {
		p.AudioBitrate = meta.Some(avg / 1000)
	}
	return nil
}

func readAudioSpecificConfig(r *io.SectionReader, p *Mp4Properties) error {
	var ab [2]byte
	if _, err := io.ReadFull(r, ab[:]); err != nil {
		return err
	}
	objectType := ab[0] >> 3
	frequencyIndex := ((ab[0] & 0x07) << 1) | (ab[1] >> 7)
	var channelConf byte
	extended := false
	if objectType == 31 {
		extended = true
		objectType = 32 + ((ab[0]&7)<<3 | (ab[1] >> 5))
		frequencyIndex = (ab[1] >> 1) & 0x0F
	}
	if !validAudioObjectType(objectType) {
		return &Mp4ParseError{Message: "invalid audio object type"}
	}
	p.ExtendedAudioObjectType = meta.Some(AudioObjectType(objectType))
	switch {
	case frequencyIndex == 0x0F:
		var rate24 [3]byte
		if _, err := io.ReadFull(r, rate24[:]); err != nil {
			return err
		}
		explicit := uint32(rate24[0])<<16 | uint32(rate24[1])<<8 | uint32(rate24[2])
		var sampleRate uint32
		if extended {
			// An escaped object type consumes six extra bits. One rate bit
			// remains in ab, and the low bit of explicit starts channelConfiguration.
			sampleRate = uint32(ab[1]&1)<<23 | explicit>>1
			var c [1]byte
			if _, err := io.ReadFull(r, c[:]); err != nil {
				return err
			}
			channelConf = byte(explicit&1)<<3 | c[0]>>5
		} else {
			// Seven rate bits are already present in the second byte.
			sampleRate = uint32(ab[1]&0x7f)<<17 | explicit>>7
			channelConf = byte((explicit >> 3) & 15)
		}
		if sampleRate > 0 {
			p.SampleRate = meta.Some(sampleRate)
		}
	case int(frequencyIndex) < len(mp4SampleRates):
		p.SampleRate = meta.Some(mp4SampleRates[frequencyIndex])
		if extended {
			var c [1]byte
			if _, err := io.ReadFull(r, c[:]); err != nil {
				return err
			}
			channelConf = (ab[1]&1)<<3 | c[0]>>5
		} else {
			channelConf = (ab[1] >> 3) & 0x0F
		}
	}
	if channelConf > 0 {
		p.Channels = meta.Some(util.AACChannelCount(channelConf))
	}
	if objectType == 36 {
		var ident [4]byte
		if _, err := io.ReadFull(r, ident[:]); err != nil {
			return err
		}
		if string(ident[:]) == "ALS\x00" {
			var rate uint32
			if err := binary.Read(r, binary.BigEndian, &rate); err != nil {
				return err
			}
			p.SampleRate = meta.Some(rate)
			if _, err := r.Seek(4, io.SeekCurrent); err != nil {
				return err
			}
			var ch uint16
			if err := binary.Read(r, binary.BigEndian, &ch); err != nil {
				return err
			}
			p.Channels = meta.Some(uint8(ch) + 1)
		}
	}
	return nil
}

// mp4AlacProperties parses the inner "alac" box of an alac sample entry.
func mp4AlacProperties(r *bytes.Reader, stsdLen int64, mode meta.ParsingMode, p *Mp4Properties) error {
	// The entire stsd buffer must be exactly 80 bytes
	if stsdLen != 80 {
		return nil
	}
	alac, err := mp4ReadBoxBound(r, uint64(r.Len()), mode) // #nosec G115 -- bytes.Reader.Len() is a non-negative int
	if err != nil || alac == nil || string(alac.name[:]) != "alac" {
		// Rust swallows a missing/unexpected alac (`let Ok(Some(alac))`).
		return nil
	}
	p.Codec = Mp4CodecALAC
	// Version (4) + samples per frame (4) + compatible version (1)
	if _, err := r.Seek(9, io.SeekCurrent); err != nil {
		return err
	}
	sampleSize, err := r.ReadByte()
	if err != nil {
		return err
	}
	p.BitDepth = meta.Some(sampleSize)
	// Rice history mult + initial history + parameter limit (3)
	if _, err := r.Seek(3, io.SeekCurrent); err != nil {
		return err
	}
	ch, err := r.ReadByte()
	if err != nil {
		return err
	}
	p.Channels = meta.Some(ch)
	// Max run (2) + max frame size (4)
	if _, err := r.Seek(6, io.SeekCurrent); err != nil {
		return err
	}
	var br, rate uint32
	if err := binary.Read(r, binary.BigEndian, &br); err != nil {
		return err
	}
	p.AudioBitrate = meta.Some(br / 1000)
	if err := binary.Read(r, binary.BigEndian, &rate); err != nil {
		return err
	}
	p.SampleRate = meta.Some(rate)
	return nil
}

// mp4FlacProperties parses the dfLa STREAMINFO of a fLaC sample entry.
func mp4FlacProperties(r *bytes.Reader, mode meta.ParsingMode, p *Mp4Properties) error {
	p.Codec = Mp4CodecFLAC
	if r.Len() == 0 {
		return nil
	}
	dfla, err := mp4ReadBoxBound(r, uint64(r.Len()), mode) // #nosec G115 -- bytes.Reader.Len() is a non-negative int
	if err != nil {
		// Rust's `let Some(dfla) = stsd.next()?` propagates header errors but
		// accepts a missing atom.
		return err
	}
	if dfla == nil || string(dfla.name[:]) != "dfLa" {
		return nil
	}
	// Version (1) + flags (3)
	if _, err := r.Seek(4, io.SeekCurrent); err != nil {
		return err
	}
	// Rust: `dfla.len - 12 < 18` with `len` including the 8-byte header, i.e.
	// payload - 4 < 18. (`size` is already the payload length.)
	if int64(dfla.size)-4 < 18 { // #nosec G115 -- dfLa size only gates this comparison; absurd extended sizes wrap negative and take the conservative early-return branch, and reads stay inside the in-memory stsd buffer
		return nil
	}
	// 4-byte FLAC metadata block header (last-block flag, type, 24-bit len)
	if _, err := r.Seek(4, io.SeekCurrent); err != nil {
		return err
	}
	// STREAMINFO: 10 bytes of block/frame sizes, then packed rate/channels/bps
	var si [18]byte
	if _, err := io.ReadFull(r, si[:]); err != nil {
		return err
	}
	packed := binary.BigEndian.Uint64(si[10:])
	p.SampleRate = meta.Some(uint32(packed >> 44))
	p.Channels = meta.Some(uint8((packed>>41)&0x7) + 1)
	p.BitDepth = meta.Some(uint8((packed>>36)&0x1F) + 1)
	return nil
}

// mp4WalkUdta descends udta → meta (fullbox) → ilst.
func mp4WalkUdta(reader io.ReadSeeker, end int64, parseOptions meta.ParseOptions) (*Ilst, error) {
	// Rust `ilst_from_udta`: `reader.next()?` errors propagate; `Ok(None)`
	// ends the scan. next() enforces the parsing mode.
	for {
		pos, _ := reader.Seek(0, io.SeekCurrent)
		if pos >= end {
			return nil, nil
		}
		h, err := mp4ReadBoxBound(reader, uint64(end-pos), parseOptions.ParsingMode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil {
			return nil, err
		}
		if h == nil {
			return nil, nil
		}
		boxEnd := h.pos + int64(h.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		if string(h.name[:]) == "meta" {
			// meta is normally a fullbox (4-byte version+flags), but some
			// encoders write it as a plain container — Rust `meta_is_full`
			// decides by the first child ident.
			full, err := mp4MetaIsFull(reader, h)
			if err != nil {
				return nil, err
			}
			if full {
				if _, err := reader.Seek(4, io.SeekCurrent); err != nil {
					return nil, err
				}
			}
			for {
				pos, _ := reader.Seek(0, io.SeekCurrent)
				if pos >= boxEnd {
					return nil, nil
				}
				mh, err := mp4ReadBoxBound(reader, uint64(boxEnd-pos), parseOptions.ParsingMode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
				if err != nil {
					return nil, err
				}
				if mh == nil {
					return nil, nil
				}
				if string(mh.name[:]) == "ilst" {
					return ParseIlst(reader, mh.pos+int64(mh.size), parseOptions) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
				}
				if _, err := reader.Seek(mh.pos+int64(mh.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
					return nil, err
				}
			}
		}
		if _, err := reader.Seek(boxEnd, io.SeekStart); err != nil {
			return nil, err
		}
	}
}

// FileType implements meta.AudioFile.
func (f *Mp4File) FileType() meta.FileType { return meta.FileTypeMp4 }

// GetProperties implements meta.AudioFile.
func (f *Mp4File) GetProperties() *meta.FileProperties {
	fp := f.Properties.FileProperties()
	return &fp
}

// ContainsTag implements meta.AudioFile.
func (f *Mp4File) ContainsTag() bool { return f.Ilst.IsSome() }

// ContainsTagType implements meta.AudioFile.
func (f *Mp4File) ContainsTagType(t meta.TagType) bool {
	return t == meta.TagTypeMp4Ilst && f.Ilst.IsSome()
}

// TaggedFile converts to a [meta.TaggedFile].
func (f *Mp4File) TaggedFile() *meta.TaggedFile {
	var tags []*meta.Tag
	if t, ok := f.Ilst.Get(); ok {
		tags = append(tags, t.Tag())
	}
	return meta.NewTaggedFile(meta.FileTypeMp4, tags, *f.GetProperties())
}

// SavePath implements meta.AudioFile.
func (f *Mp4File) SavePath(path string, wo meta.WriteOptions) error {
	return meta.SaveToPath(path, f, wo)
}

// TagTypes implements meta.AudioFile.
func (f *Mp4File) TagTypes() []meta.TagType {
	return meta.PresentTagTypes(f.ContainsTagType, meta.TagTypeMp4Ilst)
}

// Conflicts implements meta.AudioFile.
func (f *Mp4File) Conflicts() [][2]meta.TagType { return nil }

// SaveFile implements meta.AudioFile.
func (f *Mp4File) SaveFile(file meta.FileLike, wo meta.WriteOptions) error {
	if t, ok := f.Ilst.Get(); ok {
		return t.SaveTo(file, wo)
	}
	return nil
}

// RemoveFromPath implements meta.AudioFile.
func (f *Mp4File) RemoveFromPath(path string, t meta.TagType) error {
	return meta.RemoveTagFromPath(path, t)
}

// mp4UpdateBoxSize adjusts a box's size field after its payload changed by
// delta. Handles both normal (32-bit) and largesize (64-bit) boxes. Unlike
// Rust (which promotes to an extended-size box), a normal box that would
// exceed u32 is an error rather than a silent truncation.
func mp4UpdateBoxSize(file meta.FileLike, box *mp4BoxHeader, delta int64) error {
	newTotal := int64(box.size) + delta + int64(box.hdr) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions; hdr is 8 or 16
	if box.hdr == 16 {
		if _, err := file.Seek(box.pos-8, io.SeekStart); err != nil {
			return err
		}
		var sz [8]byte
		binary.BigEndian.PutUint64(sz[:], uint64(newTotal)) // #nosec G115 -- mirrors Rust write_atom_size arithmetic on the signed size difference; negative totals cannot occur for valid atom layouts
		_, err := file.Write(sz[:])
		return err
	}
	if newTotal > math.MaxUint32 {
		return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
	}
	if _, err := file.Seek(box.pos-int64(box.hdr), io.SeekStart); err != nil { // #nosec G115 -- box.hdr is the box header length (8 or 16), a small constant
		return err
	}
	var sz [4]byte
	binary.BigEndian.PutUint32(sz[:], uint32(newTotal)) // #nosec G115 -- guarded by the newTotal > math.MaxUint32 check immediately above
	_, err := file.Write(sz[:])
	return err
}

// Offset tables live in movie tracks and fragment track boxes.
var mp4OffsetUpdateContainers = map[string]bool{
	"moov": true, "udta": true, "moof": true, "traf": true, "trak": true,
	"mdia": true, "minf": true, "stbl": true,
}

// mp4UpdateChunkOffsets shifts every `stco`/`co64` chunk offset inside `moov`
// and every explicit fragment base data offset at or beyond shiftPos by delta.
// The file is walked post-edit,
// so box positions already reflect the shift; only the stored offsets are
// adjusted.
func mp4UpdateChunkOffsets(file meta.FileLike, moov *mp4BoxHeader, fragments []*mp4BoxHeader, shiftPos, delta int64) error {
	if delta == 0 {
		return nil
	}
	if moov != nil {
		// moov's own start always precedes the edit point; its end grew
		moovEnd := moov.pos + int64(moov.size) + delta // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		if err := mp4WalkOffsetAtoms(file, moov.pos, moovEnd, false, shiftPos, delta); err != nil {
			return &meta.FileEncodingError{Source: err}
		}
	}
	for _, fragment := range fragments {
		// Both moof and mfra can follow the edited movie.
		fragmentStart := fragment.pos
		if fragmentStart >= shiftPos {
			fragmentStart += delta
		}
		if err := mp4WalkOffsetAtoms(file, fragmentStart, fragmentStart+int64(fragment.size), true, shiftPos, delta); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			return &meta.FileEncodingError{Source: err}
		}
	}
	return nil
}

// mp4WalkOffsetAtoms recursively walks container children between start and
// end, adjusting offset atoms it finds.
func mp4WalkOffsetAtoms(file meta.FileLike, start, end int64, fragmentMode bool, shiftPos, delta int64) error {
	for pos := start; pos+8 <= end; {
		if _, err := file.Seek(pos, io.SeekStart); err != nil {
			return err
		}
		h, err := mp4ReadBox(file)
		if err != nil || h == nil {
			// Rust's atom tree only contains atoms it could parse — an
			// unreadable child just ends the walk, it doesn't fail.
			break
		}
		atomEnd := h.pos + int64(h.size)        // #nosec G115 -- mirrors Rust's u64 atom arithmetic (start + len) in the AtomWriter tree walk, which wraps identically in release builds
		if atomEnd > end || int64(h.size) < 0 { // #nosec G115 -- the conversion itself is the wraparound guard: negative sizes end the walk
			break
		}
		name := string(h.name[:])
		var adjErr error
		switch {
		case !fragmentMode && name == "stco":
			adjErr = mp4ShiftChunks(file, h, 4, shiftPos, delta)
		case !fragmentMode && name == "co64":
			adjErr = mp4ShiftChunks(file, h, 8, shiftPos, delta)
		case fragmentMode && name == "tfra":
			adjErr = mp4ShiftTfra(file, h, shiftPos, delta)
		case fragmentMode && name == "tfhd":
			adjErr = mp4ShiftTfhd(file, h, shiftPos, delta)
		}
		if adjErr != nil {
			return adjErr
		}
		if mp4OffsetUpdateContainers[name] {
			if err := mp4WalkOffsetAtoms(file, h.pos, atomEnd, fragmentMode, shiftPos, delta); err != nil {
				return err
			}
		}
		pos = atomEnd
	}
	return nil
}

// Both sample tables use a FullBox header and a 32-bit entry count.
func mp4ShiftChunks(file meta.FileLike, h *mp4BoxHeader, width uint32, shiftPos, delta int64) error {
	if h.size < 8 || (width != 4 && width != 8) {
		return &meta.SizeMismatchError{}
	}
	count, err := mp4ReadU32At(file, h.pos+4)
	if err != nil {
		return err
	}
	if uint64(count)*uint64(width) > h.size-8 {
		return &meta.SizeMismatchError{}
	}
	for i := range int64(count) {
		if err := mp4ShiftOffset(file, h.pos+8+i*int64(width), int64(width), shiftPos, delta); err != nil {
			return err
		}
	}
	return nil
}

// tfra stores an absolute moof offset after each timestamp. The last
// three fields in each entry use independent widths encoded as size-1.
func mp4ShiftTfra(file meta.FileLike, h *mp4BoxHeader, shiftPos, delta int64) error {
	if h.size < 16 {
		return &meta.SizeMismatchError{}
	}
	var header [16]byte
	if _, err := file.Seek(h.pos, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return err
	}
	if header[0] > 1 {
		return &Mp4ParseError{Message: "unsupported tfra version"}
	}
	width := 4 + 4*int64(header[0])
	sizes := header[11]
	trafWidth := 1 + int64((sizes>>4)&3)
	trunWidth := 1 + int64((sizes>>2)&3)
	sampleWidth := 1 + int64(sizes&3)
	stride := 2*width + trafWidth + trunWidth + sampleWidth
	count := binary.BigEndian.Uint32(header[12:])
	if uint64(count)*uint64(stride) > h.size-16 {
		return &meta.SizeMismatchError{}
	}
	for i := range int64(count) {
		if err := mp4ShiftOffset(file, h.pos+16+i*stride+width, width, shiftPos, delta); err != nil {
			return err
		}
	}
	return nil
}

// Reject unrepresentable offsets while the write is still staged in memory.
func mp4ShiftOffset(file meta.FileLike, pos, width, shiftPos, delta int64) error {
	var buf [8]byte
	field := buf[8-width:]
	if _, err := file.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.ReadFull(file, field); err != nil {
		return err
	}
	if shiftPos < 0 {
		return &meta.SizeMismatchError{}
	}
	off := binary.BigEndian.Uint64(buf[:])
	if off < uint64(shiftPos) {
		return nil
	}
	if delta < 0 {
		if off < uint64(-delta) {
			return &meta.SizeMismatchError{}
		}
		off -= uint64(-delta)
	} else {
		if math.MaxUint64-off < uint64(delta) {
			return &meta.TooMuchDataError{}
		}
		off += uint64(delta)
	}
	if width == 4 && off > math.MaxUint32 {
		return &meta.TooMuchDataError{}
	}
	binary.BigEndian.PutUint64(buf[:], off)
	if _, err := file.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	_, err := file.Write(field)
	return err
}

// mp4ShiftTfhd updates a tfhd atom's base data offset when present.
func mp4ShiftTfhd(file meta.FileLike, h *mp4BoxHeader, shiftPos, delta int64) error {
	// FullBox version/flags and track_ID precede the optional offset.
	if h.size < 8 {
		return &meta.SizeMismatchError{}
	}
	var b [8]byte
	if _, err := file.Seek(h.pos, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.ReadFull(file, b[:]); err != nil {
		return err
	}
	if b[3]&1 == 0 {
		return nil
	}
	if h.size < 16 {
		return &meta.SizeMismatchError{}
	}
	return mp4ShiftOffset(file, h.pos+8, 8, shiftPos, delta)
}

func mp4ReadU32At(file meta.FileLike, pos int64) (uint32, error) {
	var b [4]byte
	if _, err := file.Seek(pos, io.SeekStart); err != nil {
		return 0, err
	}
	if _, err := io.ReadFull(file, b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b[:]), nil
}

// mp4FreeAtom builds a `free` padding atom of `size` bytes (header included).
// Rust `write_free_atom` pads with 0x01 bytes.
func mp4FreeAtom(size uint32) []byte {
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b[:4], size)
	copy(b[4:8], "free")
	for i := 8; i < len(b); i++ {
		b[i] = 1
	}
	return b
}

// mp4HdlrAtom is the `hdlr` atom written inside `meta` when creating a new
// udta/meta subtree (moov.udta.meta.hdlr).
var mp4HdlrAtom = []byte{
	0, 0, 0, 33,
	'h', 'd', 'l', 'r',
	0, 0, 0, 0, // version + flags
	0, 0, 0, 0, // predefined
	'm', 'd', 'i', 'r', // component subtype
	'a', 'p', 'p', 'l', // component manufacturer
	0, 0, 0, 0, 0, 0, 0, 0, 0, // flags/flags mask/name reserved
}

// mp4WriteIlst replaces the ilst atom (or adds one under moov/udta/meta).
func mp4WriteIlst(file meta.FileLike, tag *meta.Tag, writeOptions meta.WriteOptions) error {
	return mp4WriteIlstData(file, IlstFromTag(tag), writeOptions)
}

// memFileLike is an in-memory [meta.FileLike] used to stage MP4 writes: the whole
// file is edited in a buffer (like Rust's `AtomWriter` Cursor) and flushed
// back in a single write, so a mid-write error can't corrupt the file.
type memFileLike struct {
	buf []byte
	pos int64
}

func (m *memFileLike) Read(p []byte) (int, error) {
	if m.pos >= int64(len(m.buf)) {
		return 0, io.EOF
	}
	n := copy(p, m.buf[m.pos:])
	m.pos += int64(n)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (m *memFileLike) Write(p []byte) (int, error) {
	end := m.pos + int64(len(p))
	if end > int64(len(m.buf)) {
		nb := make([]byte, end)
		copy(nb, m.buf)
		m.buf = nb
	}
	n := copy(m.buf[m.pos:], p)
	m.pos += int64(n)
	return n, nil
}

func (m *memFileLike) Seek(off int64, whence int) (int64, error) {
	var n int64
	switch whence {
	case io.SeekStart:
		n = off
	case io.SeekCurrent:
		n = m.pos + off
	case io.SeekEnd:
		n = int64(len(m.buf)) + off
	}
	if n < 0 {
		return m.pos, fmt.Errorf("mp4: negative seek position %d", n)
	}
	m.pos = n
	return n, nil
}

func (m *memFileLike) Truncate(size int64) error {
	if size < int64(len(m.buf)) {
		m.buf = m.buf[:size]
	} else {
		m.buf = append(m.buf, make([]byte, size-int64(len(m.buf)))...)
	}
	if m.pos > size {
		m.pos = size
	}
	return nil
}

func (m *memFileLike) Len() (int64, error) { return int64(len(m.buf)), nil }

// mp4WriteIlstData is the concrete `Ilst` variant of [mp4WriteIlst].
func mp4WriteIlstData(file meta.FileLike, ilst *Ilst, writeOptions meta.WriteOptions) error {
	// Stage the whole file in memory — Rust performs all fallible work on a
	// Cursor and only writes back once the new layout is complete.
	end, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	// Rust's `read_to_end` has no allocation limit here, so don't apply one.
	if end < 0 || uint64(end) > uint64(math.MaxInt) {
		return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
	}
	buf := make([]byte, int(end))
	if _, err := io.ReadFull(file, buf); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	mem := &memFileLike{buf: buf}
	if err := mp4WriteIlstDataInner(mem, ilst, writeOptions); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if _, err := file.Write(mem.buf); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if err := file.Truncate(int64(len(mem.buf))); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	return nil
}

// mp4ImportantContainers mirrors Rust's `IMPORTANT_CONTAINERS` — the
// containers `ContextualAtom::read` recurses into when building the write
// tree. `meta` is intentionally absent: Rust leaves it a leaf (the
// `META_ATOM_IDENT` check is unreachable upstream).
var mp4ImportantContainers = map[[4]byte]bool{
	{'m', 'o', 'o', 'v'}: true,
	{'u', 'd', 't', 'a'}: true,
	{'m', 'o', 'o', 'f'}: true,
	{'t', 'r', 'a', 'k'}: true,
	{'m', 'd', 'i', 'a'}: true,
	{'m', 'i', 'n', 'f'}: true,
	{'s', 't', 'b', 'l'}: true,
}

// mp4ValidateAtomTree mirrors `AtomWriter::new_from_file`: it walks every
// atom under [start, end) and errors when a nested important container's
// children fail to consume it exactly ("unable to read entire container").
func mp4ValidateAtomTree(file meta.FileLike, end int64, mode meta.ParsingMode) error {
	return mp4ValidateAtoms(file, end, mode, false)
}

func mp4ValidateAtoms(file meta.FileLike, end int64, mode meta.ParsingMode, container bool) error {
	for {
		pos, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		remaining := end - pos
		if remaining <= 0 {
			return nil
		}
		if remaining < 8 {
			if container {
				return &Mp4ParseError{Message: "unable to read entire container"}
			}
			return nil
		}
		h, err := mp4ReadBoxBound(file, uint64(remaining), mode)
		if err != nil {
			return err
		}
		if h == nil {
			if container {
				return &Mp4ParseError{Message: "unable to read entire container"}
			}
			return nil
		}
		boxEnd := h.pos + int64(h.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		if boxEnd > end {
			return &meta.SizeMismatchError{}
		}
		if mp4ImportantContainers[h.name] {
			if _, err := file.Seek(h.pos, io.SeekStart); err != nil {
				return err
			}
			if err := mp4ValidateAtoms(file, boxEnd, mode, true); err != nil {
				return err
			}
		}
		if _, err := file.Seek(boxEnd, io.SeekStart); err != nil {
			return err
		}
	}
}

// mp4WriteParseError wraps a parse failure hit while writing, mirroring
// Rust's `map_err(FileParseError::from)?` into a FileEncodingError.
func mp4WriteParseError(src error) error {
	return &meta.FileEncodingError{FileType: meta.FileTypeMp4, Source: &meta.FileParseError{FileType: meta.FileTypeMp4, Source: src}}
}

func mp4WriteIlstDataInner(file meta.FileLike, ilst *Ilst, writeOptions meta.WriteOptions) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	streamEnd, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	mode := writeOptions.ParseOptions.ParsingMode
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}

	// Rust `write_to` runs `verify_mp4` first — the file must start with a
	// valid `ftyp` atom.
	// Its errors surface as `FileParseError` (`verify_mp4(..).map_err(FileParseError::from)`).
	first, err := mp4ReadBoxBound(file, uint64(streamEnd), mode) // #nosec G115 -- streamEnd is a non-negative Seek(0, SeekEnd) position
	if err != nil {
		return mp4WriteParseError(err)
	}
	if first == nil || string(first.name[:]) != "ftyp" {
		return mp4WriteParseError(&Mp4ParseError{Source: &meta.UnknownFormatError{}})
	}
	if first.size < 4 {
		return mp4WriteParseError(util.NewNotEnoughDataError(12))
	}
	var brand [4]byte
	if _, err := io.ReadFull(file, brand[:]); err != nil {
		return mp4WriteParseError(&Mp4ParseError{Source: err})
	}
	if _, err := util.Utf8DecodeStr(brand[:]); err != nil {
		return mp4WriteParseError(&Mp4ParseError{Message: "malformed ftyp major brand"})
	}

	// Rust builds the ContextualAtom tree up front; malformed containers
	// fail the write before anything is modified.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if err := mp4ValidateAtomTree(file, streamEnd, mode); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}

	// Find the movie, fragments and random access indexes before editing ilst.
	var moov *mp4BoxHeader
	var fragments []*mp4BoxHeader
	for {
		pos, _ := file.Seek(0, io.SeekCurrent)
		if pos >= streamEnd {
			break
		}
		h, err := mp4ReadBoxBound(file, uint64(streamEnd-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		if h == nil {
			break
		}
		// The first movie can be followed by multiple fragments.
		switch string(h.name[:]) {
		case "moov":
			if moov == nil {
				moov = h
			}
		case "moof", "mfra":
			fragments = append(fragments, h)
		}
		if err := mp4SkipBox(file, h); err != nil {
			return &meta.FileEncodingError{Source: err}
		}
	}
	if moov == nil {
		return mp4WriteParseError(&Mp4ParseError{Message: `file does not contain a "moov" atom`})
	}

	// Encode the ilst atom
	ilstData, err := encodeIlst(ilst)
	if err != nil {
		return &meta.FileEncodingError{Source: &meta.TagEncodingError{TagType: meta.TagTypeMp4Ilst, HasTagType: true, Source: err}}
	}

	// Find udta/meta/ilst inside moov
	if _, err := file.Seek(moov.pos, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	moovEnd := moov.pos + int64(moov.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	var udtaBox *mp4BoxHeader
	for {
		pos, _ := file.Seek(0, io.SeekCurrent)
		if pos >= moovEnd {
			break
		}
		h, err := mp4ReadBoxBound(file, uint64(moovEnd-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		if h == nil {
			break
		}
		if string(h.name[:]) == "udta" {
			// Rust's `find_child_atom` uses the first matching child
			udtaBox = h
			break
		}
		if _, err := file.Seek(h.pos+int64(h.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			return &meta.FileEncodingError{Source: err}
		}
	}

	if udtaBox == nil {
		// Create udta/meta/ilst; it is inserted at the start of moov (below)
		if len(ilstData) == 0 {
			return nil
		}
		var udta bytes.Buffer
		udta.WriteString("udta")
		var metaBox bytes.Buffer
		metaBox.WriteString("meta")
		metaBox.Write([]byte{0, 0, 0, 0}) // fullbox header
		metaBox.Write(mp4HdlrAtom)
		metaBox.Write(ilstData)
		if uint64(metaBox.Len())+4 > math.MaxUint32 { // #nosec G115 -- bytes.Buffer.Len() is a non-negative int; this conversion is itself the overflow guard
			return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
		}
		var metaHdr [4]byte
		binary.BigEndian.PutUint32(metaHdr[:], uint32(metaBox.Len()+4)) // #nosec G115 -- guarded by the math.MaxUint32 check immediately above
		udta.Write(metaHdr[:])
		udta.Write(metaBox.Bytes())
		if uint64(udta.Len())+4 > math.MaxUint32 { // #nosec G115 -- bytes.Buffer.Len() is a non-negative int; this conversion is itself the overflow guard
			return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
		}
		var udtaHdr [4]byte
		binary.BigEndian.PutUint32(udtaHdr[:], uint32(udta.Len()+4)) // #nosec G115 -- guarded by the math.MaxUint32 check immediately above
		var out bytes.Buffer
		out.Write(udtaHdr[:])
		out.Write(udta.Bytes())
		// Rust puts a created `udta` at the start of `moov` (data_start)
		insertPos := moov.pos
		if err := meta.Splice(file, uint64(insertPos), uint64(insertPos), out.Bytes()); err != nil { // #nosec G115 -- insertPos is moov.pos, a non-negative payload offset inside the staged in-memory file
			return &meta.FileEncodingError{Source: err}
		}
		// Fix moov size
		if err := mp4UpdateBoxSize(file, moov, int64(out.Len())); err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		return mp4UpdateChunkOffsets(file, moov, fragments, insertPos, int64(out.Len()))
	}

	// udta exists: find meta inside it
	if _, err := file.Seek(udtaBox.pos, io.SeekStart); err != nil {
		return &meta.FileEncodingError{Source: err}
	}
	udtaEnd := udtaBox.pos + int64(udtaBox.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
	var metaBox, ilstBox *mp4BoxHeader
	var metaChildren []*mp4BoxHeader
	for {
		pos, _ := file.Seek(0, io.SeekCurrent)
		if pos >= udtaEnd {
			break
		}
		h, err := mp4ReadBoxBound(file, uint64(udtaEnd-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
		if err != nil {
			return &meta.FileEncodingError{Source: err}
		}
		if h == nil {
			break
		}
		if string(h.name[:]) == "meta" {
			metaBox = h
			// A `meta` atom is usually "full" (version+flags precede its
			// children), but a non-full `meta` nests children immediately
			// (Rust `meta_is_full`).
			full, err := mp4MetaIsFull(file, h)
			if err != nil {
				return &meta.FileEncodingError{Source: err}
			}
			if full {
				if _, err := file.Seek(4, io.SeekCurrent); err != nil {
					return &meta.FileEncodingError{Source: err}
				}
			}
			metaEnd := h.pos + int64(h.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			for {
				pos, _ := file.Seek(0, io.SeekCurrent)
				if pos >= metaEnd {
					break
				}
				mh, err := mp4ReadBoxBound(file, uint64(metaEnd-pos), mode) // #nosec G115 -- loop above terminates when pos >= end, so the difference is non-negative
				if err != nil {
					return &meta.FileEncodingError{Source: err}
				}
				if mh == nil {
					break
				}
				metaChildren = append(metaChildren, mh)
				if string(mh.name[:]) == "ilst" && ilstBox == nil {
					// Rust's atom_tree uses the first `ilst` found
					ilstBox = mh
				}
				if _, err := file.Seek(mh.pos+int64(mh.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
					return &meta.FileEncodingError{Source: err}
				}
			}
			break // Rust's `find_child_atom` uses the first `meta` found
		}
		if _, err := file.Seek(h.pos+int64(h.size), io.SeekStart); err != nil { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			return &meta.FileEncodingError{Source: err}
		}
	}

	if ilstBox != nil {
		// The replace range covers the `ilst` plus any `free` atoms
		// directly adjacent to it inside `meta` (Rust `find_ilst`).
		ilstIdx := -1
		for i, ch := range metaChildren {
			if ch == ilstBox {
				ilstIdx = i
				break
			}
		}
		rangeStart := ilstBox.pos - int64(ilstBox.hdr) // #nosec G115 -- ilstBox.hdr is the box header length (8 or 16), a small constant
		rangeEnd := ilstBox.pos + int64(ilstBox.size)  // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		// Rust only expands the range over adjacent `free` atoms when
		// writing a tag — removal leaves the padding in place.
		if len(ilstData) > 0 && ilstIdx >= 0 {
			for i := ilstIdx - 1; i >= 0; i-- {
				ch := metaChildren[i]
				if string(ch.name[:]) != "free" || ch.pos+int64(ch.size) != rangeStart { // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
					break
				}
				rangeStart = ch.pos - int64(ch.hdr) // #nosec G115 -- ch.hdr is the box header length (8 or 16), a small constant
			}
			for i := ilstIdx + 1; i < len(metaChildren); i++ {
				ch := metaChildren[i]
				if string(ch.name[:]) != "free" || ch.pos-int64(ch.hdr) != rangeEnd { // #nosec G115 -- ch.hdr is the box header length (8 or 16), a small constant
					break
				}
				rangeEnd = ch.pos + int64(ch.size) // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
			}
		}

		availableSpace := rangeEnd - rangeStart
		if len(ilstData) == 0 {
			// Removal: with preferred padding the old `ilst` becomes a
			// same-size `free` atom so nothing shifts
			// (Rust `save_to_existing`).
			if writeOptions.PreferredPadding > 0 && availableSpace > 8 {
				if availableSpace > math.MaxUint32 {
					return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
				}
				ilstData = mp4FreeAtom(uint32(availableSpace))
			}
		} else if diff := availableSpace - int64(len(ilstData)); diff >= 8 {
			// Shrink by >= 8: a `free` atom fills the gap so the ancestor
			// sizes (and chunk offsets) stay put — Rust's `pad_atom`.
			if diff > math.MaxUint32 {
				return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
			}
			ilstData = append(ilstData, mp4FreeAtom(uint32(diff))...)
		} else if diff > 0 && writeOptions.PreferredPadding > 0 {
			// Shrink by < 8 with padding enabled: a `free` atom of at least
			// 8 bytes is appended and offsets do shift.
			pad := writeOptions.PreferredPadding
			if pad < 8 {
				pad = 8
			}
			ilstData = append(ilstData, mp4FreeAtom(pad)...)
		}

		if err := meta.Splice(file, uint64(rangeStart), uint64(rangeEnd), ilstData); err != nil { // #nosec G115 -- range bounds are positions of validated ilst/free atoms inside the staged in-memory file, non-negative by construction
			return &meta.FileEncodingError{Source: err}
		}
		// Fix ancestor sizes
		delta := int64(len(ilstData)) - availableSpace
		if delta != 0 {
			for _, box := range []*mp4BoxHeader{metaBox, udtaBox, moov} {
				if box == nil {
					continue
				}
				if err := mp4UpdateBoxSize(file, box, delta); err != nil {
					return &meta.FileEncodingError{Source: err}
				}
			}
		}
		return mp4UpdateChunkOffsets(file, moov, fragments, rangeStart, delta)
	}
	if len(ilstData) == 0 {
		return nil
	}
	if metaBox != nil {
		// Insert ilst at end of meta
		insertPos := metaBox.pos + int64(metaBox.size)                                            // #nosec G115 -- box payload size validated <= the enclosing bound by mp4ReadBoxBound, whose avail derives from int64 stream positions
		if err := meta.Splice(file, uint64(insertPos), uint64(insertPos), ilstData); err != nil { // #nosec G115 -- insertPos is the end offset of a validated meta box inside the staged in-memory file, non-negative by construction
			return &meta.FileEncodingError{Source: err}
		}
		delta := int64(len(ilstData))
		for _, box := range []*mp4BoxHeader{metaBox, udtaBox, moov} {
			if err := mp4UpdateBoxSize(file, box, delta); err != nil {
				return &meta.FileEncodingError{Source: err}
			}
		}
		return mp4UpdateChunkOffsets(file, moov, fragments, insertPos, delta)
	}
	// udta exists without meta: create meta/ilst inside it
	var metaOut bytes.Buffer
	metaOut.WriteString("meta")
	metaOut.Write([]byte{0, 0, 0, 0}) // fullbox header
	metaOut.Write(mp4HdlrAtom)
	metaOut.Write(ilstData)
	if uint64(metaOut.Len())+4 > math.MaxUint32 { // #nosec G115 -- bytes.Buffer.Len() is a non-negative int; this conversion is itself the overflow guard
		return &meta.FileEncodingError{Source: &meta.TooMuchDataError{}}
	}
	var metaHdr [4]byte
	binary.BigEndian.PutUint32(metaHdr[:], uint32(metaOut.Len()+4)) // #nosec G115 -- guarded by the math.MaxUint32 check immediately above
	var out bytes.Buffer
	out.Write(metaHdr[:])
	out.Write(metaOut.Bytes())
	// Rust puts a created `meta` at the start of `udta` (data_start)
	insertPos := udtaBox.pos
	if err := meta.Splice(file, uint64(insertPos), uint64(insertPos), out.Bytes()); err != nil { // #nosec G115 -- insertPos is udtaBox.pos, a non-negative payload offset inside the staged in-memory file
		return &meta.FileEncodingError{Source: err}
	}
	delta := int64(out.Len())
	for _, box := range []*mp4BoxHeader{udtaBox, moov} {
		if err := mp4UpdateBoxSize(file, box, delta); err != nil {
			return &meta.FileEncodingError{Source: err}
		}
	}
	return mp4UpdateChunkOffsets(file, moov, fragments, insertPos, delta)
}

// EncodeMp4Ilst encodes a generic tag as an ilst atom (includes the box header).
func EncodeMp4Ilst(tag *meta.Tag) ([]byte, error) {
	return encodeIlst(IlstFromTag(tag))
}

// mp4AtomName converts a raw 4-byte atom name to a lookup key, translating
// the 0xA9 byte to U+00A9 (©).
func mp4AtomName(raw [4]byte) string {
	out := make([]rune, 0, 4)
	for _, b := range raw {
		if b == 0xA9 {
			out = append(out, '©')
		} else {
			out = append(out, rune(b))
		}
	}
	return string(out)
}

// mp4NameFromKey converts a UTF-8 ilst key back to a 4-byte atom name,
// translating U+00A9 to the single byte 0xA9.
func mp4NameFromKey(key string) string {
	out := make([]byte, 0, 4)
	for _, r := range key {
		switch {
		case r == '©':
			out = append(out, 0xA9)
		case r < 0x100:
			out = append(out, byte(r)) // #nosec G115 -- rune bounded to < 0x100 by the switch case guard
		}
	}
	return string(out)
}

func init() {
	meta.RegisterFormatReader(meta.FileTypeMp4, func(rs io.ReadSeeker, opts meta.ParseOptions) (*meta.TaggedFile, error) {
		f, err := Mp4FileReadFrom(rs, opts)
		if err != nil {
			return nil, err
		}
		return f.TaggedFile(), nil
	})
	meta.RegisterFormatWriter(meta.FileTypeMp4, func(file *meta.VerifiedFile, tag *meta.Tag, writeOptions meta.WriteOptions) error {
		if tag.TagType() != meta.TagTypeMp4Ilst {
			return &meta.FileEncodingError{Source: &meta.UnsupportedTagError{}}
		}
		return mp4WriteIlst(file.File(), tag, writeOptions)
	})
	meta.RegisterTagDumper(meta.TagTypeMp4Ilst, func(tag *meta.Tag, writer io.Writer, writeOptions meta.WriteOptions) error {
		data, err := EncodeMp4Ilst(tag)
		if err != nil {
			return err
		}
		_, err = writer.Write(data)
		return err
	})
}
