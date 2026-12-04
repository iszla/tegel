package blog

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

func testImages(t *testing.T) *Images {
	t.Helper()
	d := testDB(t)
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir()))
	st := storage.New(app)
	im := &Images{db: d, dir: st.Dir("blog_images"), proc: images.New(app), now: fixedNow}
	tegeltest.Start(t, app)
	return im
}

func fixedNow() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }

func photo(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.RGBA{R: 200, A: 255})
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func serve(ctx context.Context, im *Images, id, size string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	im.Serve(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/x", nil), id, size)
	return rec
}

func TestUploadVariantsAndServe(t *testing.T) {
	im := testImages(t)
	ctx := ctxFor("acme")
	img, err := im.Upload(ctx, "usr_1", bytes.NewReader(photo(t, 1500, 1000)))
	if err != nil {
		t.Fatal(err)
	}
	if img.Width != 1500 || img.ContentType != "image/jpeg" || img.URL("/blog") != "/blog/images/"+img.ID+"/1280" {
		t.Fatalf("got %+v %s", img, img.URL("/blog"))
	}
	if rec := serve(ctx, im, img.ID, "640"); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") == "public, max-age=31536000, immutable" {
		t.Fatalf("before variants: falls back to the original, not cached for good: %d %s", rec.Code, rec.Header().Get("Cache-Control"))
	}
	n, err := im.MakeVariants(ctx)
	if err != nil || n != 1 {
		t.Fatalf("variants: %d %v", n, err)
	}
	rec := serve(ctx, im, img.ID, "640")
	cfg, _, err := image.DecodeConfig(rec.Body)
	if err != nil || cfg.Width != 640 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("640: %v %d %s", err, cfg.Width, rec.Header().Get("Cache-Control"))
	}
	if rec := serve(ctx, im, img.ID, "orig"); rec.Code != http.StatusOK {
		t.Fatalf("orig: %d", rec.Code)
	}
	if rec := serve(ctx, im, img.ID, "1920"); rec.Code != http.StatusOK {
		t.Fatalf("a width at least the image's serves the original: %d", rec.Code)
	}
	for _, size := range []string{"999", "../x", ""} {
		if rec := serve(ctx, im, img.ID, size); rec.Code != http.StatusNotFound {
			t.Errorf("size %s: %d", size, rec.Code)
		}
	}
	if n, _ := im.MakeVariants(ctx); n != 0 {
		t.Fatalf("variants made twice: %d", n)
	}
}

func TestUploadRejectsNonImages(t *testing.T) {
	im := testImages(t)
	if _, err := im.Upload(ctxFor("acme"), "usr_1", bytes.NewReader([]byte("GIF89a..."))); !errors.Is(err, images.ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestImagesStayInTheirTenant(t *testing.T) {
	im := testImages(t)
	var id string
	tenanttest.Isolation(t, func(ctx context.Context) error {
		img, err := im.Upload(ctx, "usr_1", bytes.NewReader(photo(t, 100, 50)))
		id = img.ID
		return err
	}, map[string]tenanttest.Probe{
		"serve": func(ctx context.Context) (bool, error) { return serve(ctx, im, id, "orig").Code == http.StatusOK, nil },
		"list":  func(ctx context.Context) (bool, error) { l, err := im.List(ctx); return len(l) > 0, err },
	})
}
