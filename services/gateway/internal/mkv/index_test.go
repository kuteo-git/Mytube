package mkv

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

const (
	video, audio, text = 1, 2, 17
	pad                = 3000 // of picture data, so the index is far from the head
)

func build(id uint32, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	return append(append(idBytes(id), binary.BigEndian.AppendUint64(nil, 1<<56|uint64(len(b)))...), b...)
}

func number(id uint32, v uint64) []byte {
	b := binary.BigEndian.AppendUint64(nil, v)
	return build(id, b)
}

func idBytes(id uint32) []byte {
	return bytes.TrimLeft(binary.BigEndian.AppendUint32(nil, id), "\x00")
}

func track(n, kind uint64) []byte { return build(0xAE, number(0xD7, n), number(0x83, kind)) }

// point is one moment of the index: when, and where each track's block is.
func point(at uint64, tracks ...uint64) []byte {
	parts := [][]byte{number(0xB3, at)}
	for _, t := range tracks {
		parts = append(parts, build(0xB7, number(0xF7, t), number(0xF1, at*10)))
	}
	return build(0xBB, parts...)
}

// film is a Matroska file with `points` as its index, last in the file.
func film(tracks []byte, points ...[]byte) (file []byte, indexAt int) {
	head := build(0x1A45DFA3, []byte("matroska"))
	seek := func(at uint64) []byte {
		return build(0x114D9B74, build(0x4DBB, build(0x53AB, idBytes(0x1C53BB6B)), number(0x53AC, at)))
	}
	rest := append(build(0x1654AE6B, tracks), build(0x1F43B675, bytes.Repeat([]byte{7}, pad))...)
	at := uint64(len(seek(0)) + len(rest))
	body := bytes.Join([][]byte{seek(at), rest, build(0x1C53BB6B, points...)}, nil)
	file = append(head, build(0x18538067, body)...)
	return file, len(file) - len(body) + int(at)
}

func read(t *testing.T, file []byte) []byte {
	t.Helper()
	got, err := io.ReadAll(VideoIndexed(bytes.NewReader(file)))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

var threeTracks = bytes.Join([][]byte{track(video, 1), track(audio, 2), track(text, 17)}, nil)

func TestTheIndexKeepsOnlyThePicturesPositions(t *testing.T) {
	file, at := film(threeTracks, point(0, video, audio), point(5, text), point(8, video, audio, text), point(9, audio))
	got := read(t, file)
	if len(got) != len(file) {
		t.Fatalf("the file changed length: %d, was %d", len(got), len(file))
	}
	if !bytes.Equal(got[:at], file[:at]) {
		t.Fatal("something before the index changed")
	}
	index, void := split(t, got[at:])
	if want := append(point(0, video), point(8, video)...); !bytes.Equal(normal(t, index), normal(t, want)) {
		t.Fatalf("the index holds\n%x\nwant\n%x", index, want)
	}
	if len(bytes.Trim(void, "\x00")) != 0 {
		t.Fatal("the room left is not empty")
	}
}

// A player asks for the file in ranges, starting anywhere.
func TestEveryRangeAgreesWithTheWhole(t *testing.T) {
	file, at := film(threeTracks, point(0, video, audio), point(8, video, audio, text))
	whole := read(t, file)
	for _, from := range []int{0, at - 5, at, at + 3, at + 40, len(file) - 1} {
		r := VideoIndexed(bytes.NewReader(file))
		if _, err := r.Seek(int64(from), io.SeekStart); err != nil {
			t.Fatal(err)
		}
		var got []byte
		for b := make([]byte, 7); ; {
			n, err := r.Read(b)
			got = append(got, b[:n]...)
			if err != nil {
				break
			}
		}
		if !bytes.Equal(got, whole[from:]) {
			t.Errorf("from %d the bytes differ from the whole file's", from)
		}
	}
}

func TestAFileWithNothingToTakeOutIsServedAsItIs(t *testing.T) {
	pictureOnly, _ := film(threeTracks, point(0, video), point(8, video))
	noPicture, _ := film(bytes.Join([][]byte{track(audio, 2)}, nil), point(0, audio))
	unindexedPicture, _ := film(threeTracks, point(0, audio), point(3, text))
	full, at := film(threeTracks, point(0, video, audio), point(8, video, audio))
	broken := bytes.Clone(full)
	copy(broken[at+12:], bytes.Repeat([]byte{0}, 20))
	for name, file := range map[string][]byte{
		"only the picture indexed": pictureOnly,
		"no picture":               noPicture,
		"picture not indexed":      unindexedPicture,
		"cut short in the index":   full[:len(full)-9],
		"cut short in the head":    full[:30],
		"a broken index":           broken,
		"an mp4":                   append([]byte("\x00\x00\x00\x18ftypisom"), make([]byte, 400)...),
		"empty":                    {},
	} {
		if !bytes.Equal(read(t, file), file) {
			t.Errorf("%s: the file was changed", name)
		}
	}
}

// split parts what is where the index was into its body and the filler after it.
func split(t *testing.T, b []byte) (index, void []byte) {
	t.Helper()
	first, rest, ok := next(b)
	if !ok || first.id != 0x1C53BB6B {
		t.Fatalf("no index: %x", b[:12])
	}
	filler, rest, ok := next(rest)
	if !ok || filler.id != 0xEC || len(rest) != 0 {
		t.Fatal("the index is not followed by one filler to the end")
	}
	return first.body, filler.body
}

// normal writes elements out flat, whatever width their sizes were written in.
func normal(t *testing.T, b []byte) []byte {
	t.Helper()
	var out []byte
	for len(b) > 0 {
		e, rest, ok := next(b)
		if !ok {
			t.Fatalf("not elements: %x", b)
		}
		body := e.body
		if e.id == 0xBB || e.id == 0xB7 {
			body = normal(t, body)
		}
		out, b = append(append(out, byte(e.id)), body...), rest
	}
	return out
}
