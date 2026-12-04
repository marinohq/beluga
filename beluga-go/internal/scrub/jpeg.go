package scrub

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
)

// cleanJPEG copies the markers that make the picture (tables, frame, scans) and drops every APPn segment except
// JFIF (APP0), the colour profile (APP2 "ICC_PROFILE") and Adobe's colour transform (APP14), every comment, and
// whatever follows the end of the image (phone makers' trailers). A non-default orientation from the EXIF goes
// back in as a minimal EXIF holding only that tag.
func cleanJPEG(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	var soi [2]byte
	if _, err := io.ReadFull(br, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return fmt.Errorf("%w: not a JPEG", ErrFormat)
	}
	// The header segments, held until the first non-APP marker, so the orientation EXIF can go right after APP0.
	var app0, rest bytes.Buffer
	orientation := 1
	headerDone := false
	flushHeader := func() error {
		if headerDone {
			return nil
		}
		headerDone = true
		if _, err := bw.Write(soi[:]); err != nil {
			return err
		}
		if _, err := bw.Write(app0.Bytes()); err != nil {
			return err
		}
		if orientation != 1 {
			if _, err := bw.Write(orientationExif(orientation)); err != nil {
				return err
			}
		}
		_, err := bw.Write(rest.Bytes())
		return err
	}
	var pending byte // a marker copyScan already read
	for {
		marker := pending
		pending = 0
		if marker == 0 {
			var err error
			if marker, err = nextMarker(br); err != nil {
				return wrapErr(err)
			}
		}
		switch {
		case marker == 0xD9: // EOI: the end; anything after it is dropped
			if err := flushHeader(); err != nil {
				return err
			}
			if _, err := bw.Write([]byte{0xFF, 0xD9}); err != nil {
				return err
			}
			return bw.Flush()
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // no length
			if err := flushHeader(); err != nil {
				return err
			}
			if _, err := bw.Write([]byte{0xFF, marker}); err != nil {
				return err
			}
			continue
		}
		seg, err := readSegment(br, marker)
		if err != nil {
			return wrapErr(err)
		}
		isApp := marker >= 0xE0 && marker <= 0xEF
		switch {
		case isApp || marker == 0xFE:
			body := seg[4:]
			keep := (marker == 0xE0 && (bytes.HasPrefix(body, []byte("JFIF\x00")) || bytes.HasPrefix(body, []byte("JFXX\x00")))) ||
				(marker == 0xE2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00"))) ||
				(marker == 0xEE && bytes.HasPrefix(body, []byte("Adobe")))
			if marker == 0xE1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) && orientation == 1 {
				orientation = readOrientation(body[6:])
			}
			if !keep {
				continue
			}
			switch {
			case headerDone:
				_, err = bw.Write(seg)
			case marker == 0xE0 && app0.Len() == 0:
				app0.Write(seg)
			default:
				rest.Write(seg)
			}
			if err != nil {
				return err
			}
		case marker == 0xDA: // a scan: its header, then entropy-coded data up to the next marker
			if err := flushHeader(); err != nil {
				return err
			}
			if _, err := bw.Write(seg); err != nil {
				return err
			}
			if pending, err = copyScan(bw, br); err != nil {
				return wrapErr(err)
			}
		default:
			if err := flushHeader(); err != nil {
				return err
			}
			if _, err := bw.Write(seg); err != nil {
				return err
			}
		}
	}
}

// nextMarker reads up to and including the next marker byte (after 0xFF and any fill bytes).
func nextMarker(br *bufio.Reader) (byte, error) {
	b, err := br.ReadByte()
	if err != nil {
		return 0, err
	}
	if b != 0xFF {
		return 0, fmt.Errorf("%w: no marker", ErrFormat)
	}
	for b == 0xFF {
		if b, err = br.ReadByte(); err != nil {
			return 0, err
		}
	}
	return b, nil
}

// readSegment returns 0xFF, marker, the length and the body of one segment.
func readSegment(br *bufio.Reader, marker byte) ([]byte, error) {
	var l [2]byte
	if _, err := io.ReadFull(br, l[:]); err != nil {
		return nil, err
	}
	n := be16(l[:])
	if n < 2 {
		return nil, fmt.Errorf("%w: bad segment length", ErrFormat)
	}
	seg := make([]byte, 4+n-2)
	seg[0], seg[1], seg[2], seg[3] = 0xFF, marker, l[0], l[1]
	if _, err := io.ReadFull(br, seg[4:]); err != nil {
		return nil, err
	}
	return seg, nil
}

// copyScan copies entropy-coded data, with its stuffed bytes (FF 00) and restart markers, and returns the next real
// marker, which it has read.
func copyScan(bw *bufio.Writer, br *bufio.Reader) (byte, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return 0, err
		}
		if b != 0xFF {
			if err := bw.WriteByte(b); err != nil {
				return 0, err
			}
			continue
		}
		m, err := br.ReadByte()
		for err == nil && m == 0xFF { // fill bytes
			m, err = br.ReadByte()
		}
		if err != nil {
			return 0, err
		}
		if m != 0x00 && (m < 0xD0 || m > 0xD7) {
			return m, nil
		}
		if _, err := bw.Write([]byte{0xFF, m}); err != nil {
			return 0, err
		}
	}
}

// readOrientation finds tag 0x0112 in IFD0 of a TIFF structure; 1 (as stored) when absent or unreadable.
func readOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(tiff[4:8]))
	if off < 8 || off+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[off:]))
	for i := range count {
		e := off + 2 + 12*i
		if e+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[e:]) == 0x0112 && bo.Uint16(tiff[e+2:]) == 3 {
			if v := int(bo.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orientationExif is an APP1 segment whose EXIF holds only the orientation.
func orientationExif(v int) []byte {
	body := []byte("Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08" + // TIFF header, big-endian, IFD0 at 8
		"\x00\x01" + // one entry
		"\x01\x12\x00\x03\x00\x00\x00\x01") // Orientation, SHORT, count 1
	body = append(body, 0, byte(v), 0, 0) //nolint:gosec // 1..8, from readOrientation

	body = append(body, 0, 0, 0, 0) // no next IFD
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2)) //nolint:gosec // a few dozen bytes
	return append(seg, body...)
}
