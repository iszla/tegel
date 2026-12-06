package storage_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/tegeltest"
)

var ctx = context.Background()

func TestWriteReadListDelete(t *testing.T) {
	root := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+root))
	st := storage.New(app)
	covers := st.Dir("covers")
	tegeltest.Start(t, app)

	if _, err := os.Stat(filepath.Join(root, "covers")); err != nil {
		t.Fatalf("dir not created: %v", err)
	}
	info, err := covers.Write(ctx, "ab/123.jpg", strings.NewReader("jpeg"))
	if err != nil || info.Size != 4 || info.Key != "ab/123.jpg" {
		t.Fatalf("write: %+v %v", info, err)
	}
	if err := covers.WriteFile(ctx, "x.txt", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	f, err := covers.Open("ab/123.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	_ = f.Close()
	if string(b) != "jpeg" {
		t.Fatalf("read %q", b)
	}
	if b, err := fs.ReadFile(covers.FS(), "x.txt"); err != nil || string(b) != "hello" {
		t.Fatalf("fs: %q %v", b, err)
	}
	keys, err := covers.List(ctx, "")
	if err != nil || !slices.Equal(keys, []string{"ab/123.jpg", "x.txt"}) {
		t.Fatalf("list %v %v", keys, err)
	}
	if keys, _ := covers.List(ctx, "ab/"); !slices.Equal(keys, []string{"ab/123.jpg"}) {
		t.Fatalf("prefix list %v", keys)
	}
	if p, err := covers.Path("ab/123.jpg"); err != nil || p != filepath.Join(root, "covers", "ab", "123.jpg") {
		t.Fatalf("path %s %v", p, err)
	}
	if err := covers.Delete(ctx, "ab/123.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := covers.Delete(ctx, "ab/123.jpg"); err != nil {
		t.Fatalf("deleting a missing key must succeed: %v", err)
	}
	if _, err := covers.Stat("ab/123.jpg"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat after delete: %v", err)
	}
}

// FS is taken while wiring (before start), as handlers do, and must work
// once the app has started.
func TestFSTakenBeforeStartWorksAfterStart(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir()))
	d := storage.New(app).Dir("covers")
	fsys := d.FS()
	if _, err := fsys.Open("k"); err == nil || !strings.Contains(err.Error(), "covers is not open") {
		t.Fatalf("before start: %v", err)
	}
	tegeltest.Start(t, app)
	if err := d.WriteFile(ctx, "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if b, err := fs.ReadFile(fsys, "k"); err != nil || string(b) != "v" {
		t.Fatalf("after start: %q %v", b, err)
	}
}

type failingReader struct{}

func (failingReader) Read(p []byte) (int, error) {
	copy(p, "partial")
	return 7, errors.New("network died")
}

func TestWriteIsAtomic(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir()))
	d := storage.New(app).Dir("d")
	tegeltest.Start(t, app)
	_ = d.WriteFile(ctx, "k", []byte("old"))
	if _, err := d.Write(ctx, "k", failingReader{}); err == nil {
		t.Fatal("expected error")
	}
	if b, _ := fs.ReadFile(d.FS(), "k"); string(b) != "old" {
		t.Fatalf("partial write visible: %q", b)
	}
	if keys, _ := d.List(ctx, ""); !slices.Equal(keys, []string{"k"}) {
		t.Fatalf("temp file left: %v", keys)
	}
}

func TestKeysCannotEscape(t *testing.T) {
	root := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+root))
	d := storage.New(app).Dir("d")
	tegeltest.Start(t, app)
	if err := os.Symlink("/etc", filepath.Join(root, "d", "link")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../x", "/etc/passwd", "a/../../x", "", "link/passwd"} {
		if _, err := d.Open(key); err == nil {
			t.Errorf("%q: opened", key)
		}
		if err := d.WriteFile(ctx, key, nil); err == nil {
			t.Errorf("%q: written", key)
		}
	}
}

func TestCleanupByAge(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir(), "TEGEL_STORAGE_CACHE_MAX_AGE=1h"))
	st := storage.New(app)
	cache := st.Dir("cache", storage.MaxAge(24*time.Hour))
	keep := st.Dir("keep")
	tegeltest.Start(t, app)
	_ = cache.WriteFile(ctx, "old/a", []byte("a"))
	_ = cache.WriteFile(ctx, "new", []byte("b"))
	_ = keep.WriteFile(ctx, "old", []byte("c"))
	past := time.Now().Add(-2 * time.Hour)
	for _, p := range []func() (string, error){func() (string, error) { return cache.Path("old/a") }, func() (string, error) { return keep.Path("old") }} {
		path, _ := p()
		_ = os.Chtimes(path, past, past)
	}
	n, err := cache.Cleanup(ctx)
	if err != nil || n != 1 {
		t.Fatalf("removed %d %v", n, err)
	}
	if keys, _ := cache.List(ctx, ""); !slices.Equal(keys, []string{"new"}) {
		t.Fatalf("cache %v", keys)
	}
	if n, _ := keep.Cleanup(ctx); n != 0 {
		t.Fatal("dir without max_age cleaned")
	}
	if err := cache.Touch("new"); err != nil {
		t.Fatal(err)
	}
}

func TestDirPathOverrideAndHealth(t *testing.T) {
	elsewhere := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir(), "TEGEL_STORAGE_ARCHIVE_PATH="+elsewhere))
	lib := storage.New(app).Dir("archive")
	tegeltest.Start(t, app)
	_ = lib.WriteFile(ctx, "report.pdf", []byte("x"))
	if _, err := os.Stat(filepath.Join(elsewhere, "report.pdf")); err != nil {
		t.Fatal(err)
	}
	if r := app.Health().Ready(ctx); r.Status != health.Up {
		t.Fatalf("health %+v", r)
	}
}

func TestBeforeStartAndDuplicateDirs(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_STORAGE_ROOT="+t.TempDir()))
	st := storage.New(app)
	d := st.Dir("d")
	if err := d.WriteFile(ctx, "k", nil); err == nil {
		t.Fatal("write before start must fail")
	}
	st.Dir("d")
	if err := app.Start(ctx); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err %v", err)
	}
}
