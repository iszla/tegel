// Package storage manages the app's local directories: covers, caches,
// inboxes, exports. Writes are atomic, keys can't escape their directory,
// and directories can expire old files.
package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
)

// Config is the storage config section.
type Config struct {
	// Root holds every directory without its own path.
	Root            string        `config:"root"`
	CleanupInterval time.Duration `config:"cleanup_interval"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.Root == "" {
		return errors.New("root is required")
	}
	if c.CleanupInterval <= 0 {
		return errors.New("cleanup_interval must be positive")
	}
	return nil
}

// DirConfig is the storage_<name> config section.
type DirConfig struct {
	// Path places the directory outside the root (absolute, or relative to
	// the working directory).
	Path string `config:"path"`
	// MaxAge removes files not modified for this long (0: keep forever).
	MaxAge time.Duration `config:"max_age"`
}

// Validate checks the config.
func (c DirConfig) Validate() error {
	if c.MaxAge < 0 {
		return errors.New("max_age must not be negative")
	}
	return nil
}

// DirOption sets a directory's defaults.
type DirOption func(*DirConfig)

// MaxAge expires files not modified for d (see Touch).
func MaxAge(d time.Duration) DirOption { return func(c *DirConfig) { c.MaxAge = d } }

// Storage owns the app's managed directories.
type Storage struct {
	app *core.App
	cfg Config
	log *slog.Logger

	mu   sync.Mutex
	dirs []*Dir
}

// New sets up storage under the root (default ./data).
func New(app *core.App) *Storage {
	s := &Storage{app: app, cfg: Config{Root: "data", CleanupInterval: time.Hour}, log: app.Logger("storage")}
	if err := app.Bind("storage", &s.cfg); err != nil {
		return s
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	app.Hook(core.Hook{
		Name: "storage",
		Start: func(ctx context.Context) error {
			if err := s.open(); err != nil {
				return err
			}
			go s.cleanupLoop(context.WithoutCancel(ctx), stop, done)
			return nil
		},
		Stop: func(context.Context) error {
			close(stop)
			<-done
			s.mu.Lock()
			defer s.mu.Unlock()
			var errs []error
			for _, d := range s.dirs {
				if r := d.root.Swap(nil); r != nil {
					errs = append(errs, r.Close())
				}
			}
			return errors.Join(errs...)
		},
	})
	app.Health().Add(health.Check{Name: "storage", Func: s.check})
	return s
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Dir declares a managed directory, created at start under the root unless
// storage_<name>.path places it elsewhere.
func (s *Storage) Dir(name string, opts ...DirOption) *Dir {
	d := &Dir{name: name, log: s.log.With("dir", name)}
	for _, o := range opts {
		o(&d.cfg)
	}
	if !validName.MatchString(name) {
		s.app.AddError(fmt.Errorf("storage: dir name %q must be lowercase letters, digits and _", name))
		return d
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.dirs, func(o *Dir) bool { return o.name == name }) {
		s.app.AddError(fmt.Errorf("storage: dir %q is declared twice", name))
		return d
	}
	if err := s.app.Bind("storage_"+name, &d.cfg); err != nil {
		return d
	}
	s.dirs = append(s.dirs, d)
	return d
}

func (s *Storage) open() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.dirs {
		p := d.cfg.Path
		if p == "" {
			p = filepath.Join(s.cfg.Root, d.name)
		}
		if err := os.MkdirAll(p, 0o750); err != nil {
			return fmt.Errorf("storage: creating %s: %w", p, err)
		}
		r, err := os.OpenRoot(p)
		if err != nil {
			return fmt.Errorf("storage: opening %s: %w", p, err)
		}
		d.path = p
		d.root.Store(r)
	}
	return nil
}

// check writes and removes a probe file in every directory: a full or
// read-only volume makes the app unready.
func (s *Storage) check(context.Context) error {
	s.mu.Lock()
	dirs := slices.Clone(s.dirs)
	s.mu.Unlock()
	var errs []error
	for _, d := range dirs {
		r := d.root.Load()
		if r == nil {
			errs = append(errs, fmt.Errorf("%s: not open", d.name))
			continue
		}
		name := ".health-" + rand.Text()
		if err := r.WriteFile(name, []byte("ok"), 0o600); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.name, err))
			continue
		}
		_ = r.Remove(name)
	}
	return errors.Join(errs...)
}

func (s *Storage) cleanupLoop(ctx context.Context, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	t := time.NewTicker(s.cfg.CleanupInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.mu.Lock()
			dirs := slices.Clone(s.dirs)
			s.mu.Unlock()
			for _, d := range dirs {
				if n, err := d.Cleanup(ctx); err != nil {
					d.log.WarnContext(ctx, "cleanup", "err", err)
				} else if n > 0 {
					d.log.InfoContext(ctx, "removed expired files", "count", n)
				}
			}
		}
	}
}

// Info describes a stored file.
type Info struct {
	Key     string
	Size    int64
	ModTime time.Time
}

// Dir is a managed directory. Keys are slash-separated relative paths
// ("ab/123.jpg"); parent directories are created as needed.
type Dir struct {
	name string
	cfg  DirConfig
	path string
	log  *slog.Logger
	root atomicRoot
}

type atomicRoot struct {
	mu sync.RWMutex
	r  *os.Root
}

func (a *atomicRoot) Load() *os.Root {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.r
}

func (a *atomicRoot) Store(r *os.Root) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.r = r
}

func (a *atomicRoot) Swap(r *os.Root) *os.Root {
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.r
	a.r = r
	return old
}

// ErrInvalidKey means a key is empty, absolute or escapes the directory.
var ErrInvalidKey = errors.New("storage: invalid key")

func (d *Dir) open(key string) (*os.Root, error) {
	if key == "" || !fs.ValidPath(key) || key == "." {
		return nil, fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	r := d.root.Load()
	if r == nil {
		return nil, d.notOpen()
	}
	return r, nil
}

// Name is the directory's name.
func (d *Dir) Name() string { return d.name }

// Path returns the absolute OS path of key, for tools that need one. Prefer
// the Dir methods: they can't be tricked by symlinks.
func (d *Dir) Path(key string) (string, error) {
	if _, err := d.open(key); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(d.path, filepath.FromSlash(key)))
	return abs, err
}

// Write stores r under key atomically: readers see the old file or the
// complete new one, never a partial write.
func (d *Dir) Write(_ context.Context, key string, r io.Reader) (Info, error) {
	root, err := d.open(key)
	if err != nil {
		return Info{}, err
	}
	if dir := path.Dir(key); dir != "." {
		if err := root.MkdirAll(dir, 0o750); err != nil {
			return Info{}, err
		}
	}
	tmp := path.Join(path.Dir(key), ".tmp-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return Info{}, err
	}
	n, err := io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, key)
	}
	if err != nil {
		_ = root.Remove(tmp)
		return Info{}, fmt.Errorf("storage: writing %s/%s: %w", d.name, key, err)
	}
	fi, err := root.Stat(key)
	if err != nil {
		return Info{Key: key, Size: n}, nil //nolint:nilerr // written; stat is best effort
	}
	return Info{Key: key, Size: fi.Size(), ModTime: fi.ModTime()}, nil
}

// WriteFile is Write for bytes.
func (d *Dir) WriteFile(ctx context.Context, key string, data []byte) error {
	_, err := d.Write(ctx, key, strings.NewReader(string(data)))
	return err
}

// Open opens key for reading.
func (d *Dir) Open(key string) (*os.File, error) {
	root, err := d.open(key)
	if err != nil {
		return nil, err
	}
	return root.Open(key)
}

// Stat describes key.
func (d *Dir) Stat(key string) (fs.FileInfo, error) {
	root, err := d.open(key)
	if err != nil {
		return nil, err
	}
	return root.Stat(key)
}

// Touch sets key's modification time to now, keeping it from expiring.
func (d *Dir) Touch(key string) error {
	root, err := d.open(key)
	if err != nil {
		return err
	}
	now := time.Now()
	return root.Chtimes(key, now, now)
}

// Delete removes key; a missing key is not an error.
func (d *Dir) Delete(_ context.Context, key string) error {
	root, err := d.open(key)
	if err != nil {
		return err
	}
	if err := root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// FS returns the directory as an fs.FS (for files.ServeFS), confined to it.
// It may be taken while wiring: each Open uses the directory opened at
// start, and fails while the directory is not open (before start or after
// stop).
func (d *Dir) FS() fs.FS { return dirFS{d} }

type dirFS struct{ d *Dir }

func (f dirFS) Open(name string) (fs.File, error) {
	r := f.d.root.Load()
	if r == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: f.d.notOpen()}
	}
	return r.FS().Open(name)
}

func (d *Dir) notOpen() error {
	return fmt.Errorf("storage: %s is not open (before start or after stop)", d.name)
}

// List returns the keys starting with prefix, sorted. Temp files of
// in-flight writes are skipped.
func (d *Dir) List(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	err := d.walk(ctx, func(key string, _ fs.DirEntry) error {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
		return nil
	})
	return keys, err
}

func (d *Dir) walk(ctx context.Context, fn func(key string, e fs.DirEntry) error) error {
	r := d.root.Load()
	if r == nil {
		return fmt.Errorf("storage: %s is not open", d.name)
	}
	return fs.WalkDir(r.FS(), ".", func(key string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() || strings.HasPrefix(e.Name(), ".tmp-") || strings.HasPrefix(e.Name(), ".health-") {
			return nil
		}
		return fn(key, e)
	})
}

// Cleanup removes files older than max_age (by modification time) and
// returns how many it removed. It runs every cleanup_interval.
func (d *Dir) Cleanup(ctx context.Context) (int, error) {
	if d.cfg.MaxAge == 0 {
		return 0, nil
	}
	cutoff := time.Now().Add(-d.cfg.MaxAge)
	r := d.root.Load()
	n := 0
	err := d.walk(ctx, func(key string, e fs.DirEntry) error {
		fi, err := e.Info()
		if err != nil || !fi.ModTime().Before(cutoff) {
			return nil //nolint:nilerr // vanished meanwhile: nothing to clean
		}
		if err := r.Remove(key); err == nil {
			n++
		}
		return nil
	})
	return n, err
}
