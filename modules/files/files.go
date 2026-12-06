// Package files serves files (Range, ETag, Content-Disposition) and
// receives uploads (streamed to temp files with size and type limits),
// from plain handlers and from Huma operations.
package files

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

	"github.com/iszla/tegel/core/middleware"
	"github.com/iszla/tegel/core/problem"
)

// Options control how a file is served.
type Options struct {
	// Name is the download file name (default: the file's base name).
	Name string
	// Inline shows the file in the browser instead of downloading it.
	Inline bool
	// ContentType overrides detection by the name's extension. Content is
	// never sniffed: without either, the type is application/octet-stream.
	ContentType string
	// CacheControl sets Cache-Control (default "no-cache": revalidate with
	// the ETag every time).
	CacheControl string
	// ETag overrides the default validator derived from size and mtime.
	ETag string
}

// contentTypes covers types that mime.TypeByExtension misses on minimal
// systems (alpine, distroless).
//
//nolint:gochecknoglobals // read-only table
var contentTypes = map[string]string{
	".pdf":  "application/pdf",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
	".json": "application/json",
	".zip":  "application/zip",
	".txt":  "text/plain; charset=utf-8",
}

// ContentType guesses a content type from a file name, or returns "".
func ContentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := contentTypes[ext]; ok {
		return ct
	}
	return mime.TypeByExtension(ext)
}

func mediaType(ct string) string {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return strings.ToLower(ct)
	}
	return mt
}

// scriptable reports whether a browser may run script in ct when it is
// opened directly.
func scriptable(ct string) bool {
	switch mt := mediaType(ct); mt {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml", "text/xsl", "application/xslt+xml":
		return true
	default:
		return strings.HasSuffix(mt, "+xml")
	}
}

// ServeFile serves the file at path. Missing files and directories get a
// 404 problem.
func ServeFile(w http.ResponseWriter, r *http.Request, path string, opts Options) {
	f, err := os.Open(path) //nolint:gosec // serving a path the app chose is the point
	if err != nil {
		writeOpenError(w, r, err)
		return
	}
	defer func() { _ = f.Close() }()
	serveFile(w, r, f, filepath.Base(path), opts)
}

// ServeFS serves name from fsys. Names are validated with fs.ValidPath, so
// "../" can't escape.
func ServeFS(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string, opts Options) {
	name = path.Clean(name)
	if !fs.ValidPath(name) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	f, err := fsys.Open(name)
	if err != nil {
		writeOpenError(w, r, err)
		return
	}
	defer func() { _ = f.Close() }()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "file is not seekable"))
		return
	}
	serveFile(w, r, statFile{File: f, ReadSeeker: rs}, path.Base(name), opts)
}

type statFile struct {
	fs.File
	io.ReadSeeker
}

func (s statFile) Read(p []byte) (int, error) { return s.ReadSeeker.Read(p) }

type seekStatFile interface {
	io.ReadSeeker
	Stat() (fs.FileInfo, error)
}

func writeOpenError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
}

func serveFile(w http.ResponseWriter, r *http.Request, f seekStatFile, base string, opts Options) {
	fi, err := f.Stat()
	if err != nil {
		writeOpenError(w, r, err)
		return
	}
	if fi.IsDir() {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	if opts.ETag == "" {
		opts.ETag = `"` + strconv.FormatInt(fi.Size(), 36) + "-" + strconv.FormatInt(fi.ModTime().UnixNano(), 36) + `"`
	}
	if opts.Name == "" {
		opts.Name = base
	}
	ServeContent(w, r, f, fi.ModTime(), opts)
}

// ServeContent serves content with Range and conditional request support.
// Downloads may take longer than the server's write_timeout, so the write
// deadline is lifted for this response.
func ServeContent(w http.ResponseWriter, r *http.Request, content io.ReadSeeker, modTime time.Time, opts Options) {
	h := w.Header()
	ct := opts.ContentType
	if ct == "" {
		ct = ContentType(opts.Name)
	}
	if ct == "" {
		// Never let http.ServeContent sniff an upload into text/html.
		ct = "application/octet-stream"
	}
	h.Set("Content-Type", ct)
	// Files are often uploads served from the app's own origin: types a
	// browser runs script in are only downloaded, and everything else gets
	// a CSP sandbox (except PDFs, whose built-in viewer a sandbox breaks).
	if scriptable(ct) {
		opts.Inline = false
	}
	if mediaType(ct) != "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	}
	if opts.ETag != "" {
		h.Set("ETag", opts.ETag)
	}
	cc := opts.CacheControl
	if cc == "" {
		cc = "no-cache"
	}
	h.Set("Cache-Control", cc)
	disposition := "attachment"
	if opts.Inline {
		disposition = "inline"
	}
	if opts.Name != "" {
		h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": opts.Name}))
	} else {
		h.Set("Content-Disposition", disposition)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, opts.Name, modTime, content)
}

// Stream serves the file at path from a Huma operation:
//
//	return files.Stream(path, files.Options{Name: doc.Title + ".pdf"}), nil
func Stream(path string, opts Options) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		r, w := humachi.Unwrap(ctx)
		ServeFile(w, r, path, opts)
	}}
}

// StreamFS serves name from fsys from a Huma operation.
func StreamFS(fsys fs.FS, name string, opts Options) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		r, w := humachi.Unwrap(ctx)
		ServeFS(w, r, fsys, name, opts)
	}}
}

// Upload errors; WriteError maps them to responses.
var (
	ErrTooLarge    = errors.New("upload too large")
	ErrNotAccepted = errors.New("file type not accepted")
	ErrNoFile      = errors.New("no file in request")
	ErrTooMany     = errors.New("too many files")
)

// UploadOptions limit what Receive accepts.
type UploadOptions struct {
	// MaxBytes limits the whole request body, replacing the server's
	// max_body_bytes for this request (default 32 MiB, < 0: unlimited).
	MaxBytes int64
	// Dir holds the temp files (default os.TempDir()). Put it on the same
	// filesystem as the destination so MoveTo is a rename.
	Dir string
	// Field accepts files only from this form field (default: any).
	Field string
	// MaxFiles is the number of files accepted (default 1).
	MaxFiles int
	// Accept lists allowed extensions (".pdf") or content types
	// ("application/zip", "image/*"). A type must match by name and by
	// sniffed content (a generic sniff passes, except for images); HTML
	// content passes only under an HTML name. Empty accepts everything.
	Accept []string
	// MaxFormBytes limits the form's other (non-file) fields together,
	// which are held in memory (default 1 MiB).
	MaxFormBytes int64
	// MaxFormFields limits the number of non-file fields (default 1000).
	MaxFormFields int
}

// Upload is a received file in a temp file. Move or remove it.
type Upload struct {
	// Filename is the client's file name, reduced to a safe base name.
	Filename string
	Path     string
	Size     int64
	SHA256   string
	// ContentType is sniffed from the content.
	ContentType string
}

// Remove deletes the temp file.
func (u Upload) Remove() error { return os.Remove(u.Path) }

// MoveTo moves the file to dst (creating parent directories), by rename
// when possible, else by copy.
func (u Upload) MoveTo(dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	if err := os.Rename(u.Path, dst); err == nil {
		return nil
	}
	in, err := os.Open(u.Path)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(out.Name())
		return err
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		_ = os.Remove(out.Name())
		return err
	}
	if err := os.Rename(out.Name(), dst); err != nil {
		_ = os.Remove(out.Name())
		return err
	}
	return os.Remove(u.Path)
}

// SafeName reduces a client-supplied file name to a base name without
// path separators or control characters ("upload" if nothing is left).
func SafeName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" || name == "/" {
		return "upload"
	}
	return name
}

// Receive streams the files of a multipart/form-data request into temp
// files and returns them with the form's other fields. Any other content
// type is received as one file, named by Content-Disposition. On error,
// temp files are removed.
func Receive(w http.ResponseWriter, r *http.Request, opts UploadOptions) (uploads []Upload, form map[string]string, err error) {
	if opts.MaxBytes == 0 {
		opts.MaxBytes = 32 << 20
	}
	if opts.MaxFiles == 0 {
		opts.MaxFiles = 1
	}
	if opts.MaxFormBytes == 0 {
		opts.MaxFormBytes = 1 << 20
	}
	if opts.MaxFormFields == 0 {
		opts.MaxFormFields = 1000
	}
	if opts.Dir == "" {
		opts.Dir = os.TempDir()
	}
	middleware.SetMaxBody(w, r, opts.MaxBytes)
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	defer func() {
		if err != nil {
			for _, u := range uploads {
				_ = u.Remove()
			}
			uploads = nil
		}
	}()

	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" {
		name := "upload"
		if _, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
			name = params["filename"]
		}
		u, err := receive(r.Body, name, opts)
		if err != nil {
			return nil, nil, err
		}
		return []Upload{u}, map[string]string{}, nil
	}

	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrNoFile, err)
	}
	form = map[string]string{}
	formBytes, formFields := opts.MaxFormBytes, 0
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return uploads, nil, wrapRead(err)
		}
		if part.FileName() == "" {
			if formFields++; formFields > opts.MaxFormFields {
				return uploads, nil, fmt.Errorf("%w: more than %d form fields", ErrTooLarge, opts.MaxFormFields)
			}
			b, err := io.ReadAll(io.LimitReader(part, formBytes+1))
			if err != nil {
				return uploads, nil, wrapRead(err)
			}
			if formBytes -= int64(len(b)); formBytes < 0 {
				return uploads, nil, fmt.Errorf("%w: form fields over %d bytes", ErrTooLarge, opts.MaxFormBytes)
			}
			form[part.FormName()] = string(b)
			continue
		}
		if opts.Field != "" && part.FormName() != opts.Field {
			continue
		}
		if len(uploads) == opts.MaxFiles {
			return uploads, nil, ErrTooMany
		}
		u, err := receive(part, part.FileName(), opts)
		if err != nil {
			return uploads, nil, err
		}
		uploads = append(uploads, u)
	}
	if len(uploads) == 0 {
		return nil, nil, ErrNoFile
	}
	return uploads, form, nil
}

func wrapRead(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return fmt.Errorf("%w: %w", ErrTooLarge, err)
	}
	if errors.Is(err, multipart.ErrMessageTooLarge) {
		return fmt.Errorf("%w: %w", ErrTooLarge, err)
	}
	return err
}

func receive(src io.Reader, name string, opts UploadOptions) (Upload, error) {
	u := Upload{Filename: SafeName(name)}
	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return u, wrapRead(err)
	}
	head = head[:n]
	u.ContentType = http.DetectContentType(head)
	if !accepted(opts.Accept, u.Filename, u.ContentType) {
		return u, fmt.Errorf("%w: %s", ErrNotAccepted, u.Filename)
	}
	f, err := os.CreateTemp(opts.Dir, "upload-*")
	if err != nil {
		return u, err
	}
	u.Path = f.Name()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), io.MultiReader(strings.NewReader(string(head)), src))
	if err == nil {
		err = errors.Join(f.Sync(), f.Close())
	} else {
		_ = f.Close()
	}
	if err != nil {
		_ = os.Remove(u.Path)
		return u, wrapRead(err)
	}
	u.Size, u.SHA256 = size, hex.EncodeToString(h.Sum(nil))
	return u, nil
}

// accepted checks an upload against accept. An extension entry needs the
// name's extension; a type entry needs the type by name and the sniffed
// type to match. Sniffing can't name every format, so a generic sniff
// (octet-stream, zip, plain text) passes, except for images. HTML content
// passes only under an HTML name.
func accepted(accept []string, name, sniffed string) bool {
	if len(accept) == 0 {
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	sniffed, _, _ = mime.ParseMediaType(sniffed)
	byName, _, _ := mime.ParseMediaType(ContentType(name))
	generic := sniffed == "application/octet-stream" || sniffed == "application/zip" || sniffed == "text/plain"
	htmlInDisguise := sniffed == "text/html" && byName != "text/html"
	return slices.ContainsFunc(accept, func(a string) bool {
		a = strings.ToLower(a)
		match := func(t string) bool {
			if p, ok := strings.CutSuffix(a, "*"); ok && strings.HasSuffix(p, "/") {
				return strings.HasPrefix(t, p)
			}
			return t == a
		}
		switch {
		case strings.HasPrefix(a, "."):
			return a == ext && !htmlInDisguise
		case !match(byName):
			return false
		case match(sniffed):
			return true
		default:
			return generic && !strings.HasPrefix(byName, "image/")
		}
	})
}

// WriteError writes the problem response for an upload error: 413, 415,
// 400 or 500.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	detail := ""
	switch {
	case errors.Is(err, ErrTooLarge):
		status, detail = http.StatusRequestEntityTooLarge, "upload too large"
	case errors.Is(err, ErrNotAccepted):
		status, detail = http.StatusUnsupportedMediaType, err.Error()
	case errors.Is(err, ErrNoFile), errors.Is(err, ErrTooMany):
		status, detail = http.StatusBadRequest, err.Error()
	}
	problem.Write(w, r, problem.New(status, detail))
}
