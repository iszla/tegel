package blog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
)

// Image is an uploaded image.
type Image struct {
	ID          string
	ContentType string
	Width       int
	Height      int
	// Variants are the widths made so far; empty until the variants job ran.
	Variants   []int
	UploadedBy string
	CreatedAt  time.Time
}

// URL is the image at about 1280 pixels wide under the blog's prefix.
func (i Image) URL(prefix string) string { return prefix + "/images/" + i.ID + "/1280" }

func (i Image) ext() string {
	if i.ContentType == "image/png" {
		return "png"
	}
	return "jpg"
}

// Images stores uploaded images per tenant: the cleaned original and width
// variants, made later by a job.
type Images struct {
	db     *db.DB
	dir    *storage.Dir
	proc   *images.Images
	now    func() time.Time
	widths []int
}

func (im *Images) q(query string) string { return (&Posts{db: im.db}).q(query) }

func (im *Images) sizes() []int {
	if im.widths == nil {
		return []int{640, 1280, 1920}
	}
	return im.widths
}

func key(tid, id, size, ext string) string { return tid + "/" + id + "/" + size + "." + ext }

// Upload checks and cleans an image (JPEG or PNG; images.Err* otherwise)
// and stores it.
func (im *Images) Upload(ctx context.Context, uploadedBy string, r io.Reader) (Image, error) {
	clean, err := im.proc.Process(r)
	if err != nil {
		return Image{}, err
	}
	tid := tenant.From(ctx)
	img := Image{ID: newID("img_"), ContentType: clean.ContentType, Width: clean.Width, Height: clean.Height, UploadedBy: uploadedBy, CreatedAt: im.now()}
	if err := im.dir.WriteFile(ctx, key(tid, img.ID, "orig", img.ext()), clean.Data); err != nil {
		return Image{}, err
	}
	_, err = im.db.ExecContext(ctx, im.q(`INSERT INTO blog_images (id, tenant_id, content_type, width, height, uploaded_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`), img.ID, tid, img.ContentType, img.Width, img.Height, uploadedBy, fmtTime(img.CreatedAt))
	return img, err
}

const imageColumns = `id, content_type, width, height, variants, uploaded_by, created_at`

func scanImage(row interface{ Scan(...any) error }) (Image, error) {
	var i Image
	var variants, created string
	err := row.Scan(&i.ID, &i.ContentType, &i.Width, &i.Height, &variants, &i.UploadedBy, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Image{}, ErrNotFound
	}
	for v := range strings.SplitSeq(variants, ",") {
		if n, err := strconv.Atoi(v); err == nil {
			i.Variants = append(i.Variants, n)
		}
	}
	i.CreatedAt = parseTime(sql.NullString{String: created, Valid: true})
	return i, err
}

// List returns the tenant's images, newest first.
func (im *Images) List(ctx context.Context) ([]Image, error) {
	rows, err := im.db.QueryContext(ctx, im.q(`SELECT `+imageColumns+` FROM blog_images WHERE tenant_id = ? ORDER BY created_at DESC LIMIT 500`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Image
	for rows.Next() {
		i, err := scanImage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// MakeVariants makes the width variants of the tenant's images that have
// none yet, and returns how many images it did.
func (im *Images) MakeVariants(ctx context.Context) (int, error) {
	tid := tenant.From(ctx)
	rows, err := im.db.QueryContext(ctx, im.q(`SELECT `+imageColumns+` FROM blog_images WHERE tenant_id = ? AND variants = '' LIMIT 100`), tid)
	if err != nil {
		return 0, err
	}
	var todo []Image
	for rows.Next() {
		i, err := scanImage(rows)
		if err != nil {
			_ = rows.Close()
			return 0, err
		}
		todo = append(todo, i)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	for _, i := range todo {
		f, err := im.dir.Open(key(tid, i.ID, "orig", i.ext()))
		if err != nil {
			return 0, err
		}
		data, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return 0, err
		}
		format := images.JPEG
		if i.ContentType == "image/png" {
			format = images.PNG
		}
		vs, err := im.proc.Variants(&images.Image{Format: format, ContentType: i.ContentType, Width: i.Width, Height: i.Height, Data: data})
		if err != nil {
			return 0, fmt.Errorf("image %s: %w", i.ID, err)
		}
		made := []string{"0"} // marks the image done even without variants
		for _, v := range vs {
			if err := im.dir.WriteFile(ctx, key(tid, i.ID, strconv.Itoa(v.Width), i.ext()), v.Data); err != nil {
				return 0, err
			}
			made = append(made, strconv.Itoa(v.Width))
		}
		if _, err := im.db.ExecContext(ctx, im.q(`UPDATE blog_images SET variants = ? WHERE tenant_id = ? AND id = ?`), strings.Join(made, ","), tid, i.ID); err != nil {
			return 0, err
		}
	}
	return len(todo), nil
}

// Serve answers GET images/{id}/{size}: size is "orig" or a variant
// width. A variant that isn't made yet, or a width the image doesn't
// exceed, gets the original.
func (im *Images) Serve(w http.ResponseWriter, r *http.Request, id, size string) {
	ctx := r.Context()
	i, err := scanImage(im.db.QueryRowContext(ctx, im.q(`SELECT `+imageColumns+` FROM blog_images WHERE tenant_id = ? AND id = ?`), tenant.From(ctx), id))
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		problem.Write(w, r, problem.New(status, ""))
		return
	}
	file, cache := "orig", "public, max-age=31536000, immutable"
	if size != "orig" {
		width, err := strconv.Atoi(size)
		switch {
		case err != nil || !slices.Contains(im.sizes(), width):
			problem.Write(w, r, problem.New(http.StatusNotFound, ""))
			return
		case slices.Contains(i.Variants, width):
			file = size
		case len(i.Variants) == 0 && width < i.Width:
			cache = "public, max-age=60" // the variant is on its way
		}
	}
	files.ServeFS(w, r, im.dir.FS(), key(tenant.From(ctx), i.ID, file, i.ext()), files.Options{Inline: true, CacheControl: cache})
}
