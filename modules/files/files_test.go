package files_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/tegeltest"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestServeFileRangeETagAndDisposition(t *testing.T) {
	path := writeFile(t, "report.pdf", "0123456789")
	app := tegeltest.New(t)
	app.Routes(func(r chi.Router) {
		r.Get("/dl", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFile(w, r, path, files.Options{Name: "Smörgåsbord & Co.pdf"})
		})
		r.Get("/inline", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFile(w, r, path, files.Options{Inline: true})
		})
		r.Get("/missing", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFile(w, r, path+".nope", files.Options{})
		})
		r.Get("/dir", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFile(w, r, filepath.Dir(path), files.Options{})
		})
	})
	srv := tegeltest.Start(t, app)

	res := srv.Get("/dl")
	cd := res.Header.Get("Content-Disposition")
	if res.Status != 200 || res.Body != "0123456789" || !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "filename*=utf-8''Sm%C3%B6rg%C3%A5sbord") {
		t.Fatalf("download: %d %q %q", res.Status, res.Body, cd)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("content type %q", ct)
	}
	etag := res.Header.Get("ETag")
	if etag == "" || res.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("headers %v", res.Header)
	}

	req := srv.NewRequest(http.MethodGet, "/dl", nil)
	req.Header.Set("Range", "bytes=2-4")
	if res := srv.Do(req); res.Status != http.StatusPartialContent || res.Body != "234" {
		t.Fatalf("range: %d %q", res.Status, res.Body)
	}
	req = srv.NewRequest(http.MethodGet, "/dl", nil)
	req.Header.Set("If-None-Match", etag)
	if res := srv.Do(req); res.Status != http.StatusNotModified {
		t.Fatalf("etag: %d", res.Status)
	}
	if res := srv.Get("/inline"); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("inline: %v", res.Header)
	}
	for _, p := range []string{"/missing", "/dir"} {
		if res := srv.Get(p); res.Status != http.StatusNotFound || !strings.Contains(res.Header.Get("Content-Type"), "problem") {
			t.Fatalf("%s: %d %v", p, res.Status, res.Header)
		}
	}
}

func TestServeFS(t *testing.T) {
	fsys := fstest.MapFS{"covers/1.jpg": {Data: []byte("\xff\xd8\xff jpeg"), ModTime: time.Unix(1_700_000_000, 0)}}
	app := tegeltest.New(t)
	app.Routes(func(r chi.Router) {
		r.Get("/cover/*", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFS(w, r, fsys, "covers/"+chi.URLParam(r, "*"), files.Options{Inline: true, CacheControl: "public, max-age=86400"})
		})
	})
	srv := tegeltest.Start(t, app)
	res := srv.Get("/cover/1.jpg")
	if res.Status != 200 || res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("Cache-Control") != "public, max-age=86400" || res.Header.Get("Last-Modified") == "" {
		t.Fatalf("%d %v", res.Status, res.Header)
	}
	if res := srv.Get("/cover/../../etc/passwd"); res.Status != http.StatusNotFound {
		t.Fatalf("traversal: %d", res.Status)
	}
}

type dlInput struct {
	ID string `path:"id"`
}

func TestHumaStream(t *testing.T) {
	path := writeFile(t, "a.zip", "zipped bytes")
	app := tegeltest.New(t)
	api := openapi.New(app)
	huma.Get(api, "/documents/{id}/file", func(_ context.Context, in *dlInput) (*huma.StreamResponse, error) {
		if in.ID != "1" {
			return nil, huma.Error404NotFound("no such document")
		}
		return files.Stream(path, files.Options{Name: "a.zip"}), nil
	})
	srv := tegeltest.Start(t, app)
	req := srv.NewRequest(http.MethodGet, "/documents/1/file", nil)
	req.Header.Set("Range", "bytes=0-4")
	if res := srv.Do(req); res.Status != http.StatusPartialContent || res.Body != "zippe" {
		t.Fatalf("%d %q", res.Status, res.Body)
	}
}

func multipartBody(t *testing.T, fields map[string]string, filesByField map[string][2]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for field, f := range filesByField {
		w, _ := mw.CreateFormFile(field, f[0])
		_, _ = io.WriteString(w, f[1])
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestReceiveMultipart(t *testing.T) {
	dir := t.TempDir()
	var got []files.Upload
	var form map[string]string
	app := tegeltest.New(t) // server-wide limit 4 MiB
	app.Routes(func(r chi.Router) {
		r.Post("/upload", func(w http.ResponseWriter, r *http.Request) {
			var err error
			got, form, err = files.Receive(w, r, files.UploadOptions{Dir: dir, MaxBytes: 8 << 20, Accept: []string{".pdf", ".zip"}})
			if err != nil {
				files.WriteError(w, r, err)
				return
			}
			w.WriteHeader(http.StatusCreated)
		})
	})
	srv := tegeltest.Start(t, app)

	big := strings.Repeat("x", 5<<20) // over the server default, under the route's limit
	body, ct := multipartBody(t, map[string]string{"folder": "invoices"}, map[string][2]string{"file": {"../../evil/Name.pdf", big}})
	req := srv.NewRequest(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", ct)
	if res := srv.Do(req); res.Status != http.StatusCreated {
		t.Fatalf("upload: %d %s", res.Status, res.Body)
	}
	sum := sha256.Sum256([]byte(big))
	if len(got) != 1 || got[0].Filename != "Name.pdf" || got[0].Size != int64(len(big)) || got[0].SHA256 != hex.EncodeToString(sum[:]) || form["folder"] != "invoices" {
		t.Fatalf("got %+v form %v", got, form)
	}
	if filepath.Dir(got[0].Path) != dir {
		t.Fatalf("temp file in %s", got[0].Path)
	}
	dst := filepath.Join(t.TempDir(), "lib", "report.pdf")
	if err := got[0].MoveTo(dst); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dst); err != nil || fi.Size() != int64(len(big)) {
		t.Fatalf("moved: %v", err)
	}

	for name, tc := range map[string]struct {
		file   [2]string
		status int
	}{
		"rejected type": {[2]string{"x.exe", "MZ"}, http.StatusUnsupportedMediaType},
		"too large":     {[2]string{"x.pdf", strings.Repeat("y", 9<<20)}, http.StatusRequestEntityTooLarge},
	} {
		body, ct := multipartBody(t, nil, map[string][2]string{"file": tc.file})
		req := srv.NewRequest(http.MethodPost, "/upload", body)
		req.Header.Set("Content-Type", ct)
		if res := srv.Do(req); res.Status != tc.status {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
	}
	body, ct = multipartBody(t, map[string]string{"a": "b"}, nil)
	req = srv.NewRequest(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", ct)
	if res := srv.Do(req); res.Status != http.StatusBadRequest {
		t.Errorf("no file: %d", res.Status)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed uploads left temp files: %v", entries)
	}
}

// Non-file fields are held in memory, so they are bounded on their own,
// not just by MaxBytes (which is sized for files).
func TestReceiveBoundsFormFields(t *testing.T) {
	app := tegeltest.New(t)
	app.Routes(func(r chi.Router) {
		r.Post("/upload", func(w http.ResponseWriter, r *http.Request) {
			_, _, err := files.Receive(w, r, files.UploadOptions{Dir: t.TempDir(), MaxBytes: 64 << 20})
			if err != nil {
				files.WriteError(w, r, err)
				return
			}
			w.WriteHeader(http.StatusCreated)
		})
	})
	srv := tegeltest.Start(t, app)
	fields := func(n, size int) map[string]string {
		m := map[string]string{}
		for i := range n {
			m[fmt.Sprint("f", i)] = strings.Repeat("v", size)
		}
		return m
	}
	for name, tc := range map[string]struct {
		fields map[string]string
		status int
	}{
		"within limits":        {fields(10, 1000), http.StatusCreated},
		"one field over 1 MiB": {fields(1, 1<<20+1), http.StatusRequestEntityTooLarge},
		"over 1 MiB in total":  {fields(3, 600<<10), http.StatusRequestEntityTooLarge},
		"too many fields":      {fields(1001, 0), http.StatusRequestEntityTooLarge},
	} {
		body, ct := multipartBody(t, tc.fields, map[string][2]string{"file": {"a.txt", "data"}})
		req := srv.NewRequest(http.MethodPost, "/upload", body)
		req.Header.Set("Content-Type", ct)
		if res := srv.Do(req); res.Status != tc.status {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
	}
}

func TestReceiveRawBody(t *testing.T) {
	app := tegeltest.New(t)
	var got []files.Upload
	app.Routes(func(r chi.Router) {
		r.Put("/raw", func(w http.ResponseWriter, r *http.Request) {
			var err error
			got, _, err = files.Receive(w, r, files.UploadOptions{Dir: t.TempDir()})
			if err != nil {
				files.WriteError(w, r, err)
			}
		})
	})
	srv := tegeltest.Start(t, app)
	req := srv.NewRequest(http.MethodPut, "/raw", strings.NewReader("raw data"))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Disposition", `attachment; filename="notes.txt"`)
	if res := srv.Do(req); res.Status != 200 || len(got) != 1 || got[0].Filename != "notes.txt" || got[0].Size != 8 {
		t.Fatalf("%d %+v", res.Status, got)
	}
	if err := got[0].Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(got[0].Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("not removed")
	}
}

// Uploads served from the app's origin must not run script: no sniffing,
// scriptable types only as attachments, and a CSP sandbox.
func TestServedFilesCantRunScript(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"x.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"x.html": `<script>alert(1)</script>`,
		"noext":  `<html><script>alert(1)</script></html>`,
		"a.png":  "\x89PNG\r\n\x1a\n",
		"r.pdf":  "%PDF-1.4",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := tegeltest.New(t)
	app.Routes(func(r chi.Router) {
		r.Get("/f/{name}", func(w http.ResponseWriter, r *http.Request) {
			files.ServeFile(w, r, filepath.Join(dir, chi.URLParam(r, "name")), files.Options{Inline: true})
		})
	})
	srv := tegeltest.Start(t, app)
	for _, name := range []string{"x.svg", "x.html"} {
		res := srv.Get("/f/" + name)
		if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s served inline or unsandboxed: %v", name, res.Header)
		}
	}
	if res := srv.Get("/f/noext"); strings.Contains(res.Header.Get("Content-Type"), "html") {
		t.Errorf("sniffed as %s", res.Header.Get("Content-Type"))
	}
	if res := srv.Get("/f/a.png"); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline") || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("png: %v", res.Header)
	}
	if res := srv.Get("/f/r.pdf"); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline") {
		t.Errorf("pdf: %v", res.Header)
	}
}
