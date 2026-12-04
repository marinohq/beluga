package scrub

import (
	"encoding/binary"
	"os"
)

// blankMP4 blanks the metadata of an MP4/MOV/3GP file in place: every udta and meta box in moov and in its tracks
// becomes a free box of the same size, full of zeros. That is where phones put the place and time a video was
// recorded (©xyz, the QuickTime location key) and the camera model. Sizes and offsets don't change, so the video
// still plays. It returns how many boxes it blanked. The Android app does the same (MediaRules.scrubMp4).
func blankMP4(f *os.File) (int, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	b := blanker{f: f}
	if err := b.walk(0, fi.Size(), 0); err != nil {
		return b.n, err
	}
	return b.n, nil
}

type blanker struct {
	f *os.File
	n int
}

// header returns a box's size and type, ok false at a box that doesn't fit (the walk stops there).
func (b *blanker) header(at, end int64) (size int64, typ string, long bool, ok bool, err error) {
	if at+8 > end {
		return 0, "", false, false, nil
	}
	var h [16]byte
	if _, err := b.f.ReadAt(h[:8], at); err != nil {
		return 0, "", false, false, wrapErr(err)
	}
	size, typ = int64(binary.BigEndian.Uint32(h[:4])), string(h[4:8])
	if size == 1 {
		if at+16 > end {
			return 0, "", false, false, nil
		}
		if _, err := b.f.ReadAt(h[8:16], at+8); err != nil {
			return 0, "", false, false, wrapErr(err)
		}
		size, long = int64(binary.BigEndian.Uint64(h[8:16])), true //nolint:gosec // checked against end below
	}
	if size == 0 {
		size = end - at
	}
	if size < 8 || size > end-at {
		return 0, "", false, false, nil
	}
	return size, typ, long, true, nil
}

func (b *blanker) walk(from, end int64, depth int) error {
	at := from
	for count := 0; at < end && count < 10_000; count++ {
		size, typ, long, ok, err := b.header(at, end)
		if err != nil || !ok {
			return err
		}
		switch {
		case depth > 0 && (typ == "udta" || typ == "meta"):
			if err := b.blank(at, size, long); err != nil {
				return err
			}
		case depth == 0 && typ == "moov", depth == 1 && typ == "trak":
			if err := b.walk(at+8, at+size, depth+1); err != nil {
				return err
			}
		}
		at += size
	}
	return nil
}

func (b *blanker) blank(at, size int64, long bool) error {
	if _, err := b.f.WriteAt([]byte("free"), at+4); err != nil {
		return err
	}
	pos := at + 8
	if long { // a 64-bit size stays as it is
		pos += 8
	}
	zeros := make([]byte, 64<<10)
	for left := at + size - pos; left > 0; {
		n := min(left, int64(len(zeros)))
		if _, err := b.f.WriteAt(zeros[:n], pos); err != nil {
			return err
		}
		pos, left = pos+n, left-n
	}
	b.n++
	return nil
}
