package mp4

import (
	"encoding/binary"
	"io"
	"math"
	"math/bits"

	meta "github.com/subframe7536/lofty-go/internal/meta"
)

// An initialization segment can leave mdhd.duration at zero. In that case
// accumulate the selected track's sample durations across all movie fragments.
type fragmentSource struct {
	reader      io.ReadSeeker
	root, movie *mp4BoxHeader
}

func (s fragmentSource) child(parent *mp4BoxHeader, name string) *mp4BoxHeader {
	var found *mp4BoxHeader
	if parent != nil {
		_ = mp4Children(s.reader, parent, meta.ParsingModeStrict, func(c *mp4BoxHeader) bool {
			if string(c.name[:]) != name {
				return true
			}
			found = c
			return false
		})
	}
	return found
}

func (s fragmentSource) prefix(h *mp4BoxHeader, b []byte) bool {
	if h == nil || h.size < uint64(len(b)) {
		return false
	}
	if _, err := s.reader.Seek(h.pos, io.SeekStart); err != nil {
		return false
	}
	_, err := io.ReadFull(s.reader, b)
	return err == nil
}

func (s fragmentSource) duration(track *mp4BoxHeader) uint64 {
	mvex := s.child(s.movie, "mvex")
	if mvex == nil {
		return 0
	}
	var head [24]byte
	tkhd := s.child(track, "tkhd")
	if !s.prefix(tkhd, head[:16]) {
		return 0
	}
	id := binary.BigEndian.Uint32(head[12:])
	if head[0] == 1 {
		if !s.prefix(tkhd, head[:]) {
			return 0
		}
		id = binary.BigEndian.Uint32(head[20:])
	}
	var def uint32
	if err := mp4Children(s.reader, mvex, meta.ParsingModeStrict, func(c *mp4BoxHeader) bool {
		if string(c.name[:]) == "trex" && s.prefix(c, head[:16]) && binary.BigEndian.Uint32(head[4:]) == id {
			def = binary.BigEndian.Uint32(head[12:])
			return false
		}
		return true
	}); err != nil {
		return 0
	}
	var total uint64
	valid := true
	err := mp4Children(s.reader, s.root, meta.ParsingModeStrict, func(box *mp4BoxHeader) bool {
		if string(box.name[:]) != "moof" {
			return true
		}
		err := mp4Children(s.reader, box, meta.ParsingModeStrict, func(c *mp4BoxHeader) bool {
			if string(c.name[:]) != "traf" {
				return true
			}
			d, ok := s.trackDuration(c, id, def)
			if !ok || d > math.MaxUint64-total {
				valid = false
				return false
			}
			total += d
			return true
		})
		valid = valid && err == nil
		return valid
	})
	if err != nil || !valid {
		return 0
	}
	return total
}

func (s fragmentSource) trackDuration(traf *mp4BoxHeader, id, def uint32) (uint64, bool) {
	h := s.child(traf, "tfhd")
	var b [24]byte
	if !s.prefix(h, b[:8]) {
		return 0, false
	}
	if binary.BigEndian.Uint32(b[4:]) != id {
		return 0, true
	}
	flags := b[3]
	if flags&8 != 0 {
		pos := 8
		if flags&1 != 0 {
			pos += 8
		}
		if flags&2 != 0 {
			pos += 4
		}
		if !s.prefix(h, b[:pos+4]) {
			return 0, false
		}
		def = binary.BigEndian.Uint32(b[pos:])
	}
	var total uint64
	valid := true
	err := mp4Children(s.reader, traf, meta.ParsingModeStrict, func(c *mp4BoxHeader) bool {
		if string(c.name[:]) != "trun" {
			return true
		}
		d, ok := s.runDuration(c, def)
		if !ok || d > math.MaxUint64-total {
			valid = false
			return false
		}
		total += d
		return true
	})
	return total, valid && err == nil
}

func (s fragmentSource) runDuration(h *mp4BoxHeader, def uint32) (uint64, bool) {
	var b [16]byte
	if !s.prefix(h, b[:8]) {
		return 0, false
	}
	count := uint64(binary.BigEndian.Uint32(b[4:]))
	// Optional data offset and first-sample flags precede the sample records.
	skip := 4 * bits.OnesCount8(b[3]&5)
	stride := 4 * bits.OnesCount8(b[2]&15)
	if 8+uint64(skip)+count*uint64(stride) > h.size {
		return 0, false
	}
	if b[2]&1 == 0 {
		return count * uint64(def), count == 0 || def != 0
	}
	if _, err := io.ReadFull(s.reader, b[:skip]); err != nil {
		return 0, false
	}
	// Batch fixed-width records without allocating based on an untrusted count.
	var buf [4096]byte
	var total uint64
	for count > 0 {
		n := min(count, uint64(len(buf)/stride))
		batch := buf[:n*uint64(stride)]
		if _, err := io.ReadFull(s.reader, batch); err != nil {
			return 0, false
		}
		for i := 0; i < len(batch); i += stride {
			total += uint64(binary.BigEndian.Uint32(batch[i:]))
		}
		count -= n
	}
	return total, true
}
