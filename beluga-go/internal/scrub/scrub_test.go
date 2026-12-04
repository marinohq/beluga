package scrub

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const secret = "GPS 52.5200 N 13.4050 E Pixel 9" //nolint:gosec // a fake location, not a credential

func picture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 40, 24))
	for y := range 24 {
		for x := range 40 {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 10), uint8(x ^ y), 255}) //nolint:gosec // small values
		}
	}
	return img
}

// exifWith is an APP1 EXIF segment with an orientation and the secret in an ASCII tag (as a camera writes a model).
func exifWith(orientation int) []byte {
	var t bytes.Buffer
	t.WriteString("II*\x00\x08\x00\x00\x00")
	_ = binary.Write(&t, binary.LittleEndian, uint16(2))
	_ = binary.Write(&t, binary.LittleEndian, []uint16{0x0112, 3})
	_ = binary.Write(&t, binary.LittleEndian, uint32(1))
	_ = binary.Write(&t, binary.LittleEndian, []uint16{uint16(orientation), 0}) //nolint:gosec // 1..8
	_ = binary.Write(&t, binary.LittleEndian, []uint16{0x0110, 2})              // Model
	_ = binary.Write(&t, binary.LittleEndian, uint32(len(secret)+1))
	_ = binary.Write(&t, binary.LittleEndian, uint32(8+2+24+4))
	_ = binary.Write(&t, binary.LittleEndian, uint32(0))
	t.WriteString(secret + "\x00")
	body := append([]byte("Exif\x00\x00"), t.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2)) //nolint:gosec // small
	return append(seg, body...)
}

func segment(marker byte, body string) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2)) //nolint:gosec // small
	return append(seg, body...)
}

func clean(t *testing.T, in []byte) ([]byte, Kind) {
	t.Helper()
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.WriteFile(src, in, 0o600); err != nil {
		t.Fatal(err)
	}
	kind, err := CopyClean(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(dst) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(dst); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows has no such modes
		t.Fatalf("mode %v", fi.Mode())
	}
	return out, kind
}

func samePixels(t *testing.T, a, b image.Image) {
	t.Helper()
	if a.Bounds() != b.Bounds() {
		t.Fatalf("bounds %v %v", a.Bounds(), b.Bounds())
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				t.Fatalf("pixel %d,%d differs", x, y)
			}
		}
	}
}

func TestJPEG(t *testing.T) {
	t.Parallel()
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, picture(), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	plain := enc.Bytes()
	var in bytes.Buffer
	in.Write(plain[:2]) // SOI
	in.Write(exifWith(6))
	in.Write(segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>"+secret+"</x:xmpmeta>"))
	in.Write(segment(0xED, "Photoshop 3.0\x00"+secret))
	in.Write(segment(0xE2, "ICC_PROFILE\x00\x01\x01profile"))
	in.Write(segment(0xFE, secret))
	in.Write(plain[2:])
	in.WriteString("SEFT trailer " + secret)
	out, kind := clean(t, in.Bytes())
	if kind != JPEG || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("xmpmeta")) {
		t.Fatalf("kind %q; the secret survived: %v", kind, bytes.Contains(out, []byte(secret)))
	}
	if !bytes.Contains(out, []byte("ICC_PROFILE")) {
		t.Fatal("colour profile dropped")
	}
	if !bytes.HasSuffix(out, []byte{0xFF, 0xD9}) {
		t.Fatal("not ending at EOI")
	}
	i := bytes.Index(out, []byte("Exif\x00\x00"))
	if i < 0 || readOrientation(out[i+6:]) != 6 {
		t.Fatal("orientation lost")
	}
	a, err := jpeg.Decode(bytes.NewReader(plain))
	if err != nil {
		t.Fatal(err)
	}
	b, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("cleaned JPEG doesn't decode: %v", err)
	}
	samePixels(t, a, b)
	// Upright photos get no EXIF at all.
	in.Reset()
	in.Write(plain[:2])
	in.Write(exifWith(1))
	in.Write(plain[2:])
	if out, _ := clean(t, in.Bytes()); bytes.Contains(out, []byte("Exif")) {
		t.Fatal("EXIF kept for orientation 1")
	}
}

func pngChunk(typ string, data []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(len(data))) //nolint:gosec // small
	b.WriteString(typ)
	b.Write(data)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
	return b.Bytes()
}

func TestPNG(t *testing.T) {
	t.Parallel()
	var enc bytes.Buffer
	if err := png.Encode(&enc, picture()); err != nil {
		t.Fatal(err)
	}
	plain := enc.Bytes()
	ihdrEnd := 8 + 8 + 13 + 4
	var in bytes.Buffer
	in.Write(plain[:ihdrEnd])
	in.Write(pngChunk("tEXt", []byte("Comment\x00"+secret)))
	in.Write(pngChunk("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"+secret)))
	in.Write(pngChunk("eXIf", exifWith(1)[10:]))
	in.Write(pngChunk("tIME", []byte{7, 234, 12, 4, 10, 0, 0}))
	in.Write(plain[ihdrEnd:])
	in.WriteString(secret)
	out, kind := clean(t, in.Bytes())
	if kind != PNG || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("tIME")) {
		t.Fatalf("kind %q, secret or time survived", kind)
	}
	a, _ := png.Decode(bytes.NewReader(plain))
	b, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("cleaned PNG doesn't decode: %v", err)
	}
	samePixels(t, a, b)
}

func riffChunk(fourcc string, data []byte) []byte {
	b := []byte(fourcc)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data))) //nolint:gosec // small
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func TestWebP(t *testing.T) {
	t.Parallel()
	vp8x := []byte{0x08 | 0x04 | 0x10, 0, 0, 0, 39, 0, 0, 23, 0, 0} // EXIF, XMP, alpha; 40x24
	img := []byte("\x2f fake VP8L data, odd length")
	var body []byte
	body = append(body, "WEBP"...)
	body = append(body, riffChunk("VP8X", vp8x)...)
	body = append(body, riffChunk("VP8L", img)...)
	body = append(body, riffChunk("EXIF", exifWith(1)[10:])...)
	body = append(body, riffChunk("XMP ", []byte(secret))...)
	in := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...) //nolint:gosec // small
	in = append(in, body...)
	out, kind := clean(t, in)
	if kind != WebP || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("EXIF")) {
		t.Fatalf("kind %q, metadata survived", kind)
	}
	if int(binary.LittleEndian.Uint32(out[4:8])) != len(out)-8 {
		t.Fatalf("RIFF size %d for %d bytes", binary.LittleEndian.Uint32(out[4:8]), len(out))
	}
	if out[20] != 0x10 {
		t.Fatalf("VP8X flags %#x, want only alpha", out[20])
	}
	if !bytes.Contains(out, riffChunk("VP8L", img)) {
		t.Fatal("image data changed")
	}
}

func box(typ string, children ...[]byte) []byte {
	var body []byte
	for _, c := range children {
		body = append(body, c...)
	}
	b := binary.BigEndian.AppendUint32(nil, uint32(8+len(body))) //nolint:gosec // small
	return append(append(b, typ...), body...)
}

func TestMP4(t *testing.T) {
	t.Parallel()
	mdat := box("mdat", bytes.Repeat([]byte{0xAB}, 300))
	in := bytes.Join([][]byte{
		box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2mp41")),
		box("moov",
			box("mvhd", make([]byte, 100)),
			box("udta", box("\xa9xyz", []byte("+52.5200+013.4050/")), box("\xa9mod", []byte(secret))),
			box("trak", box("tkhd", make([]byte, 84)), box("meta", []byte(secret))),
		),
		mdat,
	}, nil)
	out, kind := clean(t, in)
	if kind != MP4 || len(out) != len(in) || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("52.52")) {
		t.Fatalf("kind %q, size %d→%d, metadata survived", kind, len(in), len(out))
	}
	if !bytes.HasSuffix(out, mdat) || bytes.Count(out, []byte("free")) != 2 {
		t.Fatal("media changed, or not two boxes blanked")
	}
}

func TestDetect(t *testing.T) {
	t.Parallel()
	for head, want := range map[string]Kind{
		"\x00\x00\x00\x18ftypheic\x00\x00": "",
		"\x00\x00\x00\x18ftypqt  \x00\x00": MP4,
		"%PDF-1.7 something":               "",
		"GIF89a\x01\x00\x01\x00\x00\x00":   "",
	} {
		if got := Detect([]byte(head)); got != want {
			t.Errorf("%q: %q, want %q", head[:8], got, want)
		}
	}
}

// Another file goes as it is; a broken photo is an error and leaves no copy.
func TestOtherAndBroken(t *testing.T) {
	t.Parallel()
	if out, kind := clean(t, []byte("%PDF-1.7 "+secret)); kind != "" || !bytes.Contains(out, []byte(secret)) {
		t.Fatal("a PDF was changed")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	_ = os.WriteFile(src, []byte("\xFF\xD8\xFF\xE1\x00\x40Exif"), 0o600)
	if _, err := CopyClean(src, dst); err == nil {
		t.Fatal("a cut-off JPEG cleaned")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("a broken copy was left")
	}
}

// Nothing a file holds makes the cleaners panic or loop.
func FuzzClean(f *testing.F) {
	var j, p bytes.Buffer
	_ = jpeg.Encode(&j, picture(), nil)
	_ = png.Encode(&p, picture())
	f.Add(j.Bytes())
	f.Add(p.Bytes())
	f.Add([]byte("RIFF\x10\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"))
	f.Add(box("ftyp", []byte("isom")))
	f.Fuzz(func(t *testing.T, in []byte) {
		dir := t.TempDir()
		src := filepath.Join(dir, "in")
		if err := os.WriteFile(src, in, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = CopyClean(src, filepath.Join(dir, "out"))
	})
}
