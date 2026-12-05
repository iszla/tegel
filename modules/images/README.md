# images

Checks and cleans uploaded images. Only JPEG and PNG are accepted, recognised by their content (never by name or `Content-Type`). Every image is decoded and encoded again, so EXIF data, GPS positions, comments and anything hidden after the image data are gone.

```go
im := images.New(app)

img, err := im.Process(upload) // io.Reader, e.g. from files.Upload
switch {
case errors.Is(err, images.ErrUnsupported), errors.Is(err, images.ErrInvalid): // 415 / 400
case errors.Is(err, images.ErrTooLarge): // 413
}
// img.Format, img.ContentType, img.Width, img.Height, img.Data

variants, err := im.Variants(img) // e.g. in a jobs task: 640, 1280, 1920 wide
```

## Zero-config behaviour

- **Formats:** JPEG and PNG in. The output keeps the input's format: JPEG stays JPEG, PNG stays PNG (with its transparency). GIF, WebP, SVG and everything else return `ErrUnsupported`.
- **Orientation:** a JPEG's EXIF orientation is applied to the pixels before the metadata is dropped, so phone photos stay upright.
- **Limits:** 20 MB and 40 megapixels. Pixels are counted from the header before decoding, so a small file claiming a huge image can't exhaust memory.
- **Variants:** one per configured width narrower than the image, keeping the aspect ratio, never upscaled, narrowest first. Catmull-Rom resampling.
- **Pure Go**, no C libraries. JPEG quality 85; PNG at best compression.

## Configuration (`images` section)

| Key | Default | |
|---|---|---|
| `max_bytes` | `20971520` (20 MB) | larger uploads return `ErrTooLarge` |
| `max_pixels` | `40000000` | width × height |
| `widths` | `[640, 1280, 1920]` | variant widths |
| `jpeg_quality` | `85` | 1–100 |
| `max_concurrent` | `2` | images decoded at once (each can take a few hundred MB at the default `max_pixels`); others wait |

Colour profiles (ICC) are dropped with the rest of the metadata; images are treated as sRGB.
