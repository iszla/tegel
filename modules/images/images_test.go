package images_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/tegeltest"
)

func newImages(t *testing.T, cfg string) *images.Images {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithConfig(cfg))
	im := images.New(app)
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	return im
}

// gradient is w×h with red rising left to right and green top to bottom:
// the top-left pixel is black, so every orientation can be told apart.
func gradient(w, h int, alpha uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(255 * x / max(w-1, 1)), G: uint8(255 * y / max(h-1, 1)), A: alpha})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withExif inserts an APP1 Exif segment with the given orientation and a
// marker string standing in for GPS data.
func withExif(jpg []byte, orientation uint16) []byte {
	var tiff bytes.Buffer
	tiff.WriteString("MM\x00\x2a")
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(1))           // one entry
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{0x0112, 3}) // Orientation, SHORT
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{orientation, 0})
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	tiff.WriteString("GPS-SECRET-PLACE")
	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpg[2:]...)
}

func TestJPEGIsReencodedWithoutExif(t *testing.T) {
	im := newImages(t, "")
	in := withExif(encodeJPEG(t, gradient(300, 200, 255)), 1)
	if !bytes.Contains(in, []byte("GPS-SECRET-PLACE")) {
		t.Fatal("test input lacks the marker")
	}
	out, err := im.Process(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if out.Format != images.JPEG || out.ContentType != "image/jpeg" || out.Width != 300 || out.Height != 200 {
		t.Fatalf("got %s %s %dx%d", out.Format, out.ContentType, out.Width, out.Height)
	}
	if bytes.Contains(out.Data, []byte("GPS-SECRET-PLACE")) || bytes.Contains(out.Data, []byte("Exif")) {
		t.Fatal("metadata survived")
	}
	if _, err := jpeg.Decode(bytes.NewReader(out.Data)); err != nil {
		t.Fatalf("output is not a JPEG: %v", err)
	}
}

func TestExifOrientationIsApplied(t *testing.T) {
	im := newImages(t, "")
	src := gradient(300, 200, 255)
	for orientation, want := range map[uint16]struct {
		w, h  int
		black image.Point // where the source's black top-left corner ends up
		red   image.Point // where the source's red right edge ends up
	}{
		1: {300, 200, image.Pt(0, 0), image.Pt(299, 100)},
		2: {300, 200, image.Pt(299, 0), image.Pt(0, 100)},   // mirrored
		3: {300, 200, image.Pt(299, 199), image.Pt(0, 100)}, // 180°
		4: {300, 200, image.Pt(0, 199), image.Pt(299, 100)}, // flipped
		5: {200, 300, image.Pt(0, 0), image.Pt(100, 299)},   // transposed
		6: {200, 300, image.Pt(199, 0), image.Pt(100, 299)}, // 90° clockwise
		7: {200, 300, image.Pt(199, 299), image.Pt(100, 0)}, // transversed
		8: {200, 300, image.Pt(0, 299), image.Pt(100, 0)},   // 90° counter-clockwise
	} {
		out, err := im.Process(bytes.NewReader(withExif(encodeJPEG(t, src), orientation)))
		if err != nil {
			t.Fatal(err)
		}
		if out.Width != want.w || out.Height != want.h {
			t.Fatalf("orientation %d: %dx%d, want %dx%d", orientation, out.Width, out.Height, want.w, want.h)
		}
		img, _ := jpeg.Decode(bytes.NewReader(out.Data))
		if r, g, _, _ := img.At(want.black.X, want.black.Y).RGBA(); r > 0x2000 || g > 0x2000 {
			t.Errorf("orientation %d: black corner not at %v (r=%#x g=%#x)", orientation, want.black, r, g)
		}
		if r, _, _, _ := img.At(want.red.X, want.red.Y).RGBA(); r < 0xC000 {
			t.Errorf("orientation %d: red edge not at %v (r=%#x)", orientation, want.red, r)
		}
	}
}

func TestPNGKeepsTransparency(t *testing.T) {
	im := newImages(t, "")
	in := encodePNG(t, gradient(50, 40, 100))
	out, err := im.Process(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if out.Format != images.PNG || out.ContentType != "image/png" || out.Width != 50 || out.Height != 40 {
		t.Fatalf("got %s %dx%d", out.Format, out.Width, out.Height)
	}
	img, err := png.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(10, 10).RGBA(); a == 0xFFFF {
		t.Fatal("alpha lost")
	}
}

func TestUnsupportedFormatsAreRejected(t *testing.T) {
	im := newImages(t, "")
	var g bytes.Buffer
	if err := gif.Encode(&g, gradient(10, 10, 255), nil); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string][]byte{
		"gif":       g.Bytes(),
		"webp":      []byte("RIFF\x24\x00\x00\x00WEBPVP8 "),
		"svg":       []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		"png named": []byte("not really a png"),
		"empty":     nil,
	} {
		if _, err := im.Process(bytes.NewReader(in)); !errors.Is(err, images.ErrUnsupported) {
			t.Errorf("%s: want ErrUnsupported, got %v", name, err)
		}
	}
}

func TestBrokenImageIsRejected(t *testing.T) {
	im := newImages(t, "")
	in := encodeJPEG(t, gradient(100, 100, 255))
	if _, err := im.Process(bytes.NewReader(in[:len(in)/2])); !errors.Is(err, images.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}

func TestLimits(t *testing.T) {
	in := encodePNG(t, gradient(20, 20, 255))
	im := newImages(t, "images:\n  max_bytes: 50\n")
	if _, err := im.Process(bytes.NewReader(in)); !errors.Is(err, images.ErrTooLarge) {
		t.Fatalf("bytes: want ErrTooLarge, got %v", err)
	}
	im = newImages(t, "images:\n  max_pixels: 399\n")
	if _, err := im.Process(bytes.NewReader(in)); !errors.Is(err, images.ErrTooLarge) {
		t.Fatalf("pixels: want ErrTooLarge, got %v", err)
	}
	im = newImages(t, "images:\n  max_pixels: 400\n")
	if _, err := im.Process(bytes.NewReader(in)); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
}

func TestVariantsNeverUpscale(t *testing.T) {
	im := newImages(t, "")
	big, err := im.Process(bytes.NewReader(encodeJPEG(t, gradient(2000, 1000, 255))))
	if err != nil {
		t.Fatal(err)
	}
	vs, err := im.Variants(big)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range vs {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(v.Data))
		if err != nil || format != "jpeg" || cfg.Width != v.Width || cfg.Height != v.Height {
			t.Fatalf("variant %d: %v %s %dx%d", v.Width, err, format, cfg.Width, cfg.Height)
		}
		got = append(got, fmt.Sprintf("%dx%d", v.Width, v.Height))
	}
	if strings.Join(got, " ") != "640x320 1280x640 1920x960" {
		t.Fatalf("got %v", got)
	}

	small, _ := im.Process(bytes.NewReader(encodePNG(t, gradient(800, 400, 100))))
	vs, err = im.Variants(small)
	if err != nil || len(vs) != 1 || vs[0].Width != 640 || vs[0].Format != images.PNG {
		t.Fatalf("800 wide: %v %+v", err, vs)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, cfg := range []string{
		"images:\n  max_bytes: 0\n",
		"images:\n  max_pixels: -1\n",
		"images:\n  widths: [0]\n",
		"images:\n  jpeg_quality: 101\n",
	} {
		app := tegeltest.New(t, tegeltest.WithConfig(cfg))
		images.New(app)
		if app.Err() == nil {
			t.Errorf("%q: want an error", cfg)
		}
	}
}

// Decoding takes a few hundred MB at the default limits: only
// max_concurrent images are processed at once, the rest wait.
func TestProcessingIsLimitedToMaxConcurrent(t *testing.T) {
	im := newImages(t, "images:\n  max_concurrent: 1\n")
	data := encodePNG(t, gradient(40, 20, 255))
	release := images.Hold(im)
	done := make(chan error, 1)
	go func() {
		_, err := im.Process(bytes.NewReader(data))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("processed while every slot was taken: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
