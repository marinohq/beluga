// Package profile carries display names and profile pictures between contacts (spec/app-protocol.md §5.5): pictures
// made on this device from the user's image, checks on received ones, and the PROFILE exchange on a stream.
package profile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // the user's own image may be a GIF; only its first frame is used
	"image/jpeg"
	_ "image/png" // and PNG
	"io"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Size is the width and height of a picture made here.
const Size = 256

// MaxReceived bounds a received picture's width and height (spec §5.5).
const MaxReceived = 512

// MaxSource bounds the user's image: its file size and its width × height, checked before decoding it.
const (
	MaxSourceBytes  = 50 << 20
	MaxSourcePixels = 40_000_000
)

// ErrImage means an image that can't be used as a profile picture.
var ErrImage = errors.New("profile: not a usable picture")

// Make turns the user's image (JPEG, PNG or GIF) into a profile picture: the centre square, scaled to at most
// Size×Size, encoded again as a JPEG of at most wire.MaxPicture bytes. Encoding again drops everything but the pixels:
// location, camera, time, comments.
func Make(src []byte) ([]byte, error) {
	if len(src) > MaxSourceBytes {
		return nil, ErrImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > MaxSourcePixels {
		return nil, ErrImage
	}
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, ErrImage
	}
	sq := square(img.Bounds())
	out := scale(img, sq, min(Size, sq.Dx()))
	for q := 88; q >= 40; q -= 12 {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= wire.MaxPicture {
			return buf.Bytes(), nil
		}
	}
	return nil, ErrImage
}

// square is the largest centred square inside r.
func square(r image.Rectangle) image.Rectangle {
	side := min(r.Dx(), r.Dy())
	x := r.Min.X + (r.Dx()-side)/2
	y := r.Min.Y + (r.Dy()-side)/2
	return image.Rect(x, y, x+side, y+side)
}

// scale averages the pixels of the square sq of img into an n×n image (a box filter: each output pixel is the mean of
// the source pixels it covers), which keeps a downscaled photo smooth without a resampling library.
func scale(img image.Image, sq image.Rectangle, n int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, n, n))
	side := sq.Dx()
	for oy := range n {
		y0, y1 := sq.Min.Y+oy*side/n, sq.Min.Y+(oy+1)*side/n
		for ox := range n {
			x0, x1 := sq.Min.X+ox*side/n, sq.Min.X+(ox+1)*side/n
			var r, g, b, a, cnt uint64
			for y := y0; y < max(y1, y0+1); y++ {
				for x := x0; x < max(x1, x0+1); x++ {
					cr, cg, cb, ca := img.At(x, y).RGBA()
					r, g, b, a, cnt = r+uint64(cr), g+uint64(cg), b+uint64(cb), a+uint64(ca), cnt+1
				}
			}
			// Transparent parts become white: JPEG has no alpha, and a white background suits both themes' circles.
			av := a / cnt
			blend := func(c uint64) uint8 { return uint8((c/cnt + 0xffff - av) >> 8) } //nolint:gosec // ≤ 0xffff >> 8
			out.SetRGBA(ox, oy, color.RGBA{blend(r), blend(g), blend(b), 0xff})
		}
	}
	return out
}

// Check reports whether data is a picture a contact may send (spec §5.5): at most wire.MaxPicture bytes, a JPEG, PNG
// or WebP by its first bytes, and at most MaxReceived wide and high by its header, read before anything decodes it.
func Check(data []byte) error {
	if len(data) == 0 || len(data) > wire.MaxPicture || !wire.PictureFormat(data) {
		return ErrImage
	}
	w, h, err := dimensions(data)
	if err != nil || w < 1 || h < 1 || w > MaxReceived || h > MaxReceived {
		return ErrImage
	}
	return nil
}

// dimensions reads an image's width and height from its header.
func dimensions(data []byte) (int, int, error) {
	if string(data[:4]) == "RIFF" {
		return webpDimensions(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return cfg.Width, cfg.Height, err
}

// webpDimensions reads a WebP's canvas size from its first chunk: VP8X (extended), VP8L (lossless) or VP8 (lossy).
func webpDimensions(d []byte) (int, int, error) {
	if len(d) < 30 {
		return 0, 0, io.ErrUnexpectedEOF
	}
	u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
	switch string(d[12:16]) {
	case "VP8X":
		return 1 + u24(d[24:27]), 1 + u24(d[27:30]), nil
	case "VP8L":
		if d[20] != 0x2f {
			return 0, 0, ErrImage
		}
		b := binary.LittleEndian.Uint32(d[21:25])
		return 1 + int(b&0x3fff), 1 + int(b>>14&0x3fff), nil
	case "VP8 ":
		if d[23] != 0x9d || d[24] != 0x01 || d[25] != 0x2a {
			return 0, 0, ErrImage
		}
		return int(binary.LittleEndian.Uint16(d[26:28]) & 0x3fff), int(binary.LittleEndian.Uint16(d[28:30]) & 0x3fff), nil
	}
	return 0, 0, ErrImage
}
