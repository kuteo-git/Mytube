// Package mkv shortens the index of a Matroska film as it is served.
package mkv

import (
	"io"
	"math/bits"
)

// The elements read here, by their Matroska ids.
const (
	idEBML          = 0x1A45DFA3
	idSegment       = 0x18538067
	idSeekHead      = 0x114D9B74
	idSeek          = 0x4DBB
	idSeekID        = 0x53AB
	idSeekPosition  = 0x53AC
	idTracks        = 0x1654AE6B
	idTrackEntry    = 0xAE
	idTrackNumber   = 0xD7
	idTrackType     = 0x83
	idCluster       = 0x1F43B675
	idCues          = 0x1C53BB6B
	idCuePoint      = 0xBB
	idCuePositions  = 0xB7
	idCueTrack      = 0xF7
	idVoid          = 0xEC
	trackTypeVideo  = 1
	maxHeadElement  = 16 << 20
	maxIndexElement = 64 << 20
)

// File is what a film is read from.
type File interface {
	io.ReadSeeker
	io.ReaderAt
}

// VideoIndexed is f with only the picture's positions in its index, and the
// room that leaves filled with a Void: every other byte is where it was, so
// lengths and ranges hold. The file on disk is not touched.
//
// VLC reads the whole index before the first frame, and seeks by the picture's
// positions. One film of 44 tracks lists 88,788 of them in 1.9 MB, 8 seconds of
// the Xiaomi television's processor; the picture's are 105 KB.
//
// f itself when it is not a Matroska file or holds no index that can be read.
func VideoIndexed(f File) io.ReadSeeker {
	at, track, ok := locate(f)
	if !ok {
		return f
	}
	return &indexed{File: f, at: at, track: track}
}

type indexed struct {
	File
	at    int64 // where the index begins
	track uint64

	pos   int64
	read  bool
	short []byte // the shortened index, read when a range first reaches it
}

func (r *indexed) Seek(offset int64, whence int) (int64, error) {
	pos, err := r.File.Seek(offset, whence)
	if err == nil {
		r.pos = pos
	}
	return pos, err
}

func (r *indexed) Read(p []byte) (int, error) {
	n, err := r.File.Read(p)
	from := r.pos
	r.pos += int64(n)
	if n == 0 || r.pos <= r.at {
		return n, err
	}
	if !r.read {
		r.read, r.short = true, shortened(r.File, r.at, r.track)
	}
	if from < r.at {
		copy(p[r.at-from:n], r.short)
	} else if in := from - r.at; in < int64(len(r.short)) {
		copy(p[:n], r.short[in:])
	}
	return n, err
}

// locate finds the index and the number of the track that holds the picture.
func locate(f io.ReaderAt) (at int64, track uint64, ok bool) {
	ebml, ok := headerAt(f, 0)
	if !ok || ebml.id != idEBML {
		return 0, 0, false
	}
	segment, ok := headerAt(f, ebml.end())
	if !ok || segment.id != idSegment {
		return 0, 0, false
	}
	for next := segment.start; at == 0 || track == 0; {
		h, ok := headerAt(f, next)
		if !ok || h.id == idCluster {
			return 0, 0, false
		}
		next = h.end()
		if h.id != idSeekHead && h.id != idTracks {
			continue
		}
		body, ok := bodyOf(f, h, maxHeadElement)
		if !ok {
			return 0, 0, false
		}
		if h.id == idSeekHead && at == 0 {
			if offset, ok := indexOffset(body); ok {
				at = segment.start + int64(offset)
			}
		}
		if h.id == idTracks {
			track = pictureTrack(body)
			if track == 0 {
				return 0, 0, false
			}
		}
	}
	return at, track, true
}

func indexOffset(seekHead []byte) (uint64, bool) {
	for _, seek := range children(seekHead, idSeek) {
		if numberIn(seek, idSeekID) == idCues {
			return numberIn(seek, idSeekPosition), true
		}
	}
	return 0, false
}

func pictureTrack(tracks []byte) uint64 {
	for _, entry := range children(tracks, idTrackEntry) {
		if numberIn(entry, idTrackType) == trackTypeVideo {
			return numberIn(entry, idTrackNumber)
		}
	}
	return 0
}

// shortened is the index at `at` with only track's positions, as long as it
// was; nil when there is nothing to take out or it is not read whole.
func shortened(f io.ReaderAt, at int64, track uint64) []byte {
	h, ok := headerAt(f, at)
	if !ok || h.id != idCues {
		return nil
	}
	body, ok := bodyOf(f, h, maxIndexElement)
	if !ok {
		return nil
	}
	kept := make([]byte, 0, len(body))
	points, dropped := 0, false
	for rest := body; len(rest) > 0; {
		var point element
		if point, rest, ok = next(rest); !ok {
			return nil
		}
		if point.id != idCuePoint {
			continue
		}
		positions, found, ok := pointFor(point.body, track)
		if !ok {
			return nil
		}
		dropped = dropped || len(positions) < len(point.body)
		if found {
			points++
			kept = appendElement(kept, idCuePoint, positions)
		}
	}
	if points == 0 || !dropped {
		return nil
	}
	headLen, room := int(h.start-at), len(body)-len(kept)
	out := make([]byte, 0, headLen+len(body))
	out = append(out, 0x1C, 0x53, 0xBB, 0x6B)
	out = appendSize(out, uint64(len(kept)), headLen-4)
	out = append(out, kept...)
	return appendVoid(out, room)
}

// pointFor is one moment of the index without the other tracks' positions.
func pointFor(point []byte, track uint64) (kept []byte, found, ok bool) {
	for rest := point; len(rest) > 0; {
		before := rest
		var e element
		if e, rest, ok = next(rest); !ok {
			return nil, false, false
		}
		if e.id == idCuePositions {
			if numberIn(e.body, idCueTrack) != track {
				continue
			}
			found = true
		}
		kept = append(kept, before[:len(before)-len(rest)]...)
	}
	return kept, found, true
}

// element is one EBML element of a buffer.
type element struct {
	id   uint64
	body []byte
}

// next reads the element b begins with, and what follows it.
func next(b []byte) (e element, rest []byte, ok bool) {
	id, size, n, ok := header(b)
	if !ok || size > uint64(len(b)-n) {
		return element{}, nil, false
	}
	end := n + int(size)
	return element{id: id, body: b[n:end]}, b[end:], true
}

func children(b []byte, id uint64) (found [][]byte) {
	for len(b) > 0 {
		e, rest, ok := next(b)
		if !ok {
			return found
		}
		if e.id == id {
			found = append(found, e.body)
		}
		b = rest
	}
	return found
}

// numberIn is the unsigned number in b's first child called id, 0 for none.
func numberIn(b []byte, id uint64) (v uint64) {
	for _, body := range children(b, id) {
		for _, c := range body {
			v = v<<8 | uint64(c)
		}
		return v
	}
	return 0
}

// place is where an element of the file lies: its body is size bytes at start.
type place struct {
	id    uint64
	start int64
	size  uint64
}

func (p place) end() int64 { return p.start + int64(p.size) }

func headerAt(f io.ReaderAt, at int64) (place, bool) {
	var b [12]byte
	n, _ := f.ReadAt(b[:], at)
	id, size, length, ok := header(b[:n])
	return place{id: id, start: at + int64(length), size: size}, ok
}

func bodyOf(f io.ReaderAt, p place, most uint64) ([]byte, bool) {
	if p.size > most {
		return nil, false
	}
	b := make([]byte, p.size)
	n, _ := f.ReadAt(b, p.start)
	return b, n == len(b)
}

// header reads an element's id, its marker kept, and its size.
func header(b []byte) (id, size uint64, length int, ok bool) {
	n := width(b)
	if n == 0 || n > 4 {
		return 0, 0, 0, false
	}
	for _, c := range b[:n] {
		id = id<<8 | uint64(c)
	}
	m := width(b[n:])
	if m == 0 {
		return 0, 0, 0, false
	}
	for _, c := range b[n : n+m] {
		size = size<<8 | uint64(c)
	}
	return id, size &^ (1 << (7 * m)), n + m, true
}

// width is how many bytes the variable-length number b begins with takes, 0
// when b does not hold all of it.
func width(b []byte) int {
	if len(b) == 0 || b[0] == 0 {
		return 0
	}
	n := bits.LeadingZeros8(b[0]) + 1
	if n > len(b) {
		return 0
	}
	return n
}

func appendElement(b []byte, id byte, body []byte) []byte {
	size, n := uint64(len(body)), 1
	for size >= 1<<(7*n)-1 { // all ones means a size not known
		n++
	}
	return append(appendSize(append(b, id), size, n), body...)
}

func appendSize(b []byte, size uint64, width int) []byte {
	size |= 1 << (7 * width)
	for i := width - 1; i >= 0; i-- {
		b = append(b, byte(size>>(8*i)))
	}
	return b
}

// appendVoid fills exactly room bytes, two at least.
func appendVoid(b []byte, room int) []byte {
	width := 1
	if room > 100 {
		width = 8
	}
	empty := room - 1 - width
	return append(appendSize(append(b, idVoid), uint64(empty), width), make([]byte, empty)...)
}
