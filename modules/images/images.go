// Package images checks and cleans uploaded images: JPEG and PNG only,
// recognised by content, within size limits, re-encoded so metadata (EXIF,
// GPS position, comments) is gone, and resized into width variants.
package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/draw"

	"github.com/iszla/tegel/core"
)

// Format is an image format.
type Format string

// Formats.
const (
	JPEG Format = "jpeg"
	PNG  Format = "png"
)

// ContentType is the MIME type of f.
func (f Format) ContentType() string { return "image/" + string(f) }

// Errors from Process. All of them are the uploader's fault (answer 4xx).
var (
	ErrUnsupported = errors.New("images: only JPEG and PNG are accepted")
	ErrTooLarge    = errors.New("images: image too large")
	ErrInvalid     = errors.New("images: broken image")
)

// Config is the images section.
type Config struct {
	MaxBytes    int64 `config:"max_bytes"`
	MaxPixels   int   `config:"max_pixels"`
	Widths      []int `config:"widths"`
	JPEGQuality int   `config:"jpeg_quality"`
	// MaxConcurrent caps images decoded at once: one can take a few
	// hundred MB at the default max_pixels. Others wait their turn.
	MaxConcurrent int `config:"max_concurrent"`
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.MaxBytes < 1 {
		errs = append(errs, errors.New("max_bytes must be positive"))
	}
	if c.MaxPixels < 1 {
		errs = append(errs, errors.New("max_pixels must be positive"))
	}
	for _, w := range c.Widths {
		if w < 1 {
			errs = append(errs, fmt.Errorf("width %d must be positive", w))
		}
	}
	if c.MaxConcurrent < 1 {
		errs = append(errs, errors.New("max_concurrent must be positive"))
	}
	if c.JPEGQuality < 1 || c.JPEGQuality > 100 {
		errs = append(errs, errors.New("jpeg_quality must be 1-100"))
	}
	return errors.Join(errs...)
}

// Images processes images by its config.
type Images struct {
	cfg   Config
	slots chan struct{}
}

// New reads the images config section.
func New(app *core.App) *Images {
	im := &Images{cfg: Config{MaxBytes: 20 << 20, MaxPixels: 40_000_000, Widths: []int{640, 1280, 1920}, JPEGQuality: 85, MaxConcurrent: 2}}
	_ = app.Bind("images", &im.cfg) // errors are reported by app.Start
	im.slots = make(chan struct{}, max(1, im.cfg.MaxConcurrent))
	return im
}

// Image is a processed image.
type Image struct {
	Format        Format
	ContentType   string
	Width, Height int
	Data          []byte
}

// Process reads an upload and returns it re-encoded in its own format,
// turned upright by its EXIF orientation, without metadata. The pixel count
// is checked before decoding, so a small file claiming a huge image can't
// exhaust memory.
func (im *Images) Process(r io.Reader) (*Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, im.cfg.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > im.cfg.MaxBytes {
		return nil, fmt.Errorf("%w: over %d bytes", ErrTooLarge, im.cfg.MaxBytes)
	}
	format, err := sniff(data)
	if err != nil {
		return nil, err
	}
	defer im.slot()()
	img, err := im.decode(data, format)
	if err != nil {
		return nil, err
	}
	if format == JPEG {
		img = orient(img, exifOrientation(data))
	}
	return im.encode(img, format)
}

// Variants returns img resized to each configured width narrower than it,
// in img's format, narrowest first.
func (im *Images) Variants(img *Image) ([]*Image, error) {
	defer im.slot()()
	src, err := im.decode(img.Data, img.Format)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	var out []*Image
	for _, w := range sortedUnique(im.cfg.Widths) {
		if w >= b.Dx() {
			continue
		}
		h := max(1, (b.Dy()*w+b.Dx()/2)/b.Dx())
		var dst draw.Image = image.NewRGBA(image.Rect(0, 0, w, h))
		if img.Format == PNG {
			dst = image.NewNRGBA(dst.Bounds())
		}
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		v, err := im.encode(dst, img.Format)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// slot waits for a processing slot and returns its release.
func (im *Images) slot() func() {
	im.slots <- struct{}{}
	return func() { <-im.slots }
}

func sniff(data []byte) (Format, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return JPEG, nil
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return PNG, nil
	}
	return "", ErrUnsupported
}

func (im *Images) decode(data []byte, format Format) (image.Image, error) {
	decodeConfig, decode := jpeg.DecodeConfig, jpeg.Decode
	if format == PNG {
		decodeConfig, decode = png.DecodeConfig, png.Decode
	}
	cfg, err := decodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if cfg.Width < 1 || cfg.Height < 1 {
		return nil, ErrInvalid
	}
	if cfg.Width > im.cfg.MaxPixels/cfg.Height {
		return nil, fmt.Errorf("%w: %dx%d is over %d pixels", ErrTooLarge, cfg.Width, cfg.Height, im.cfg.MaxPixels)
	}
	img, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return img, nil
}

func (im *Images) encode(img image.Image, format Format) (*Image, error) {
	var buf bytes.Buffer
	var err error
	if format == JPEG {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: im.cfg.JPEGQuality})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img)
	}
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	return &Image{Format: format, ContentType: format.ContentType(), Width: b.Dx(), Height: b.Dy(), Data: buf.Bytes()}, nil
}

func sortedUnique(ws []int) []int {
	out := make([]int, 0, len(ws))
	for _, w := range ws {
		i := 0
		for i < len(out) && out[i] < w {
			i++
		}
		if i < len(out) && out[i] == w {
			continue
		}
		out = append(out[:i], append([]int{w}, out[i:]...)...)
	}
	return out
}
