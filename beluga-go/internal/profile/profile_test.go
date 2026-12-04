package profile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"testing"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A wide photo becomes its centre square at 256×256, a JPEG small enough for PICTURE.
func TestMakeCropsAndScales(t *testing.T) {
	t.Parallel()
	src := pngOf(t, 1200, 700, color.NRGBA{0x20, 0x80, 0xc0, 0xff})
	out, err := Make(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > wire.MaxPicture || !wire.PictureFormat(out) {
		t.Fatalf("picture of %d bytes", len(out))
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("size %v", b)
	}
	r, g, bl, _ := img.At(128, 128).RGBA()
	if r>>8 > 0x30 || g>>8 < 0x70 || bl>>8 < 0xb0 {
		t.Fatalf("colour changed: %x %x %x", r>>8, g>>8, bl>>8)
	}
	if err := Check(out); err != nil {
		t.Fatalf("own picture fails Check: %v", err)
	}
}

// A small image keeps its size; transparency turns white.
func TestMakeSmallAndTransparent(t *testing.T) {
	t.Parallel()
	out, err := Make(pngOf(t, 40, 40, color.NRGBA{0, 0, 0, 0}))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 40 {
		t.Fatalf("size %v", img.Bounds())
	}
	if r, _, _, _ := img.At(20, 20).RGBA(); r>>8 < 0xf0 {
		t.Fatalf("transparent pixel is %x, want white", r>>8)
	}
}

// Metadata in the user's image doesn't survive: the picture is made from the pixels alone.
func TestMakeDropsMetadata(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	plain := buf.Bytes()
	exif := append([]byte{0xff, 0xe1, 0x00, 0x16}, []byte("Exif\x00\x00GPS 52.5200 13.4050")...)
	src := append(append(append([]byte{}, plain[:2]...), exif...), plain[2:]...)
	if _, err := jpeg.Decode(bytes.NewReader(src)); err != nil {
		t.Fatalf("test image: %v", err)
	}
	out, err := Make(src)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("Exif")) || bytes.Contains(out, []byte("GPS")) {
		t.Fatal("metadata survived")
	}
}

// An image that claims a huge canvas is refused from its header, before decoding.
func TestMakeRefusesHugeAndBroken(t *testing.T) {
	t.Parallel()
	huge := pngOf(t, 1, 1, color.White)
	binary.BigEndian.PutUint32(huge[16:20], 100_000) // IHDR width
	binary.BigEndian.PutUint32(huge[20:24], 100_000) // and height
	for name, src := range map[string][]byte{"huge": huge, "garbage": []byte("not an image"), "empty": nil} {
		if _, err := Make(src); !errors.Is(err, ErrImage) {
			t.Errorf("%s: err %v", name, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	vp8x := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0xff, 0x00, 0x00, 0xff, 0x00, 0x00)
	vp8xBig := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0xff, 0x03, 0x00, 0x00, 0x01, 0x00)
	vp8l := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f"), 0x3f, 0xc0, 0x0f, 0x00, 0, 0, 0, 0, 0)
	vp8 := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00\x00\x00\x00\x9d\x01\x2a"), 0x80, 0x00, 0x80, 0x00)
	for name, c := range map[string]struct {
		data []byte
		ok   bool
	}{
		"png 1x1":         {pngOf(t, 1, 1, color.White), true},
		"png 512":         {pngOf(t, 512, 512, color.White), true},
		"png 513":         {pngOf(t, 513, 10, color.White), false},
		"webp vp8x 256":   {vp8x, true},
		"webp vp8x 1024":  {vp8xBig, false},
		"webp vp8l 64":    {vp8l, true},
		"webp vp8 128":    {vp8, true},
		"svg":             {[]byte("<svg/>"), false},
		"too big":         {append(pngOf(t, 1, 1, color.White), make([]byte, wire.MaxPicture)...), false},
		"truncated webp":  {[]byte("RIFF\x00\x00\x00\x00WEBPVP8X"), false},
		"png header only": {pngOf(t, 1, 1, color.White)[:20], false},
	} {
		if err := Check(c.data); (err == nil) != c.ok {
			t.Errorf("%s: err %v, want ok=%v", name, err, c.ok)
		}
	}
}

// The opener sends PROFILE; a receiver without the picture fetches it and gets it checked against the hash.
func TestSendReceive(t *testing.T) {
	t.Parallel()
	pic, err := Make(pngOf(t, 300, 300, color.NRGBA{0xff, 0, 0, 0xff}))
	if err != nil {
		t.Fatal(err)
	}
	sum := blake3.Sum256(pic)
	for _, c := range []struct {
		name     string
		prof     wire.Profile
		need     bool
		serve    []byte
		wantPic  bool
		wantFail bool
	}{
		{"portrait", wire.Profile{Version: 2, Name: "Sam", Portrait: "wave-3", Picture: []byte{}}, true, nil, false, false},
		{"picture fetched", wire.Profile{Version: 3, Name: "Sam", Picture: sum[:]}, true, pic, true, false},
		{"picture known", wire.Profile{Version: 3, Name: "Sam", Picture: sum[:]}, false, pic, false, false},
		{"picture lies", wire.Profile{Version: 3, Name: "Sam", Picture: sum[:]}, true, pngOf(t, 2, 2, color.White), false, true},
	} {
		a, b := net.Pipe()
		sent := make(chan error, 1)
		go func() {
			sent <- Send(a, &c.prof, func() []byte { return c.serve })
			_ = a.Close()
		}()
		got, data, err := Receive(b, func(*wire.Profile) bool { return c.need })
		_ = b.Close()
		if sendErr := <-sent; sendErr != nil && !c.wantFail {
			t.Errorf("%s: send: %v", c.name, sendErr)
		}
		switch {
		case c.wantFail:
			if !errors.Is(err, ErrPicture) {
				t.Errorf("%s: err %v, want ErrPicture", c.name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", c.name, err)
		case got.Name != c.prof.Name || got.Portrait != c.prof.Portrait || (data != nil) != c.wantPic:
			t.Errorf("%s: got %+v, picture %d bytes", c.name, got, len(data))
		case c.wantPic && !bytes.Equal(data, pic):
			t.Errorf("%s: picture changed", c.name)
		}
	}
}
