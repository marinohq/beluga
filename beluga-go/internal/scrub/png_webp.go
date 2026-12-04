package scrub

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

var pngSig = []byte("\x89PNG\r\n\x1a\n")

// pngDrop are the chunks that hold text, EXIF or a timestamp; the picture needs none of them.
var pngDrop = map[string]bool{"tEXt": true, "zTXt": true, "iTXt": true, "eXIf": true, "tIME": true}

// cleanPNG copies every chunk but pngDrop's, each with its own CRC, and nothing after IEND.
func cleanPNG(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	sig := make([]byte, len(pngSig))
	if _, err := io.ReadFull(br, sig); err != nil || string(sig) != string(pngSig) {
		return fmt.Errorf("%w: not a PNG", ErrFormat)
	}
	if _, err := bw.Write(sig); err != nil {
		return err
	}
	for {
		var h [8]byte
		if _, err := io.ReadFull(br, h[:]); err != nil {
			return wrapErr(err)
		}
		n := binary.BigEndian.Uint32(h[:4])
		if n > 1<<31-1 {
			return fmt.Errorf("%w: chunk too long", ErrFormat)
		}
		typ := string(h[4:])
		body := io.LimitReader(br, int64(n)+4) // data and CRC
		if pngDrop[typ] {
			if _, err := io.Copy(io.Discard, body); err != nil {
				return wrapErr(err)
			}
			continue
		}
		if _, err := bw.Write(h[:]); err != nil {
			return err
		}
		if c, err := io.Copy(bw, body); err != nil || c != int64(n)+4 {
			return wrapErr(io.ErrUnexpectedEOF)
		}
		if typ == "IEND" {
			return bw.Flush()
		}
	}
}

// cleanWebP drops the EXIF and XMP chunks, clears their flags in VP8X, and writes the RIFF size that is left. It reads
// the file twice: once for the size, once to copy.
func cleanWebP(w io.Writer, in *os.File) error {
	var hdr [12]byte
	if _, err := io.ReadFull(in, hdr[:]); err != nil || string(hdr[:4]) != "RIFF" || string(hdr[8:]) != "WEBP" {
		return fmt.Errorf("%w: not a WebP", ErrFormat)
	}
	riff := int64(binary.LittleEndian.Uint32(hdr[4:8]))
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	end := min(8+riff, fi.Size())
	type chunk struct {
		at, size int64 // header offset, data size (without the pad byte)
		fourcc   string
	}
	var chunks []chunk
	var keep int64 = 4 // "WEBP"
	for at := int64(12); at+8 <= end; {
		var h [8]byte
		if _, err := in.ReadAt(h[:], at); err != nil {
			return wrapErr(err)
		}
		size := int64(binary.LittleEndian.Uint32(h[4:]))
		padded := size + size&1
		if at+8+size > end {
			return fmt.Errorf("%w: chunk past the end", ErrFormat)
		}
		c := chunk{at: at, size: size, fourcc: string(h[:4])}
		chunks = append(chunks, c)
		if c.fourcc != "EXIF" && c.fourcc != "XMP " {
			keep += 8 + padded
		}
		at += 8 + padded
		if len(chunks) > 1<<16 {
			return fmt.Errorf("%w: too many chunks", ErrFormat)
		}
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	out := []byte("RIFF\x00\x00\x00\x00WEBP")
	binary.LittleEndian.PutUint32(out[4:8], uint32(keep)) //nolint:gosec // at most the input's own 32-bit size
	if _, err := bw.Write(out); err != nil {
		return err
	}
	for _, c := range chunks {
		if c.fourcc == "EXIF" || c.fourcc == "XMP " {
			continue
		}
		padded := c.size + c.size&1
		buf := make([]byte, 8+padded) // a missing last pad byte stays zero
		if _, err := in.ReadAt(buf[:min(8+padded, end-c.at)], c.at); err != nil && err != io.EOF {
			return wrapErr(err)
		}
		if c.fourcc == "VP8X" && c.size >= 10 {
			buf[8] &^= 0x08 | 0x04 // the EXIF and XMP flags
		}
		if _, err := bw.Write(buf); err != nil {
			return err
		}
	}
	return bw.Flush()
}
