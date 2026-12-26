package kit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// browserDir is where a service's frontend has tegel's browser files.
const browserDir = "web/src/tegel"

// themeFile is the look of a service's components: its own, so tegel only
// writes the first one.
const themeFile = "web/src/theme.css"

// browserHeadRE matches the first line of a copy, in the comments of
// JavaScript, CSS or HTML. It has the module and the hash of the code.
var browserHeadRE = regexp.MustCompile(`^(?://|/\*|<!--) From tegel (\S+) .* sha256:([0-9a-f]{64})(?: \*/| -->)?$`)

// BrowserFiles is what SyncBrowserFiles did, as slash paths in the service.
type BrowserFiles struct {
	// Written files are new or updated.
	Written []string
	// Removed files are no longer in their module.
	Removed []string
	// Edited files are left as they are, though tegel has other ones.
	Edited []string
	// Orphans are no longer in their module, but were edited, so they stay.
	Orphans []string
	// NeedSvelte are modules with components for Svelte, which the
	// service's web/package.json doesn't have.
	NeedSvelte []string
}

// browserFile is a file that a module has for services' frontends.
type browserFile struct {
	// name is where it goes in browserDir, as a slash path.
	name string
	// src is the module's own file.
	src string
}

// SyncBrowserFiles writes the browser files of mods to web/src/tegel, in a
// service whose frontend is built: browser/*.js with their types and, for
// one with Svelte, the components in folders of browser/. Unlike migrations
// they change between versions, so a copy that is out of date is replaced,
// and one that its module no longer has is removed. One that was edited,
// which its first line tells, is left alone.
//
// A module with components also has a starter/theme.css. It becomes the
// service's web/src/theme.css if there is none.
func (t *Target) SyncBrowserFiles(mods []ModuleSource) (BrowserFiles, error) {
	var done BrowserFiles
	built, svelte, err := t.frontend()
	if err != nil || !built {
		return done, err
	}
	for _, mod := range mods {
		files, components, err := mod.browserFiles()
		if err != nil {
			return done, err
		}
		if len(components) > 0 && !svelte {
			done.NeedSvelte = append(done.NeedSvelte, mod.name())
			components = nil
		}
		files = append(files, components...)
		if len(files) == 0 {
			continue
		}
		for _, f := range files {
			if err := t.copyBrowserFile(mod, f, &done); err != nil {
				return done, err
			}
		}
		if err := t.removeBrowserFiles(mod, files, &done); err != nil {
			return done, err
		}
		if len(components) > 0 {
			if err := t.startTheme(mod, &done); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

// frontend tells whether the service has a frontend that is built, and
// whether that is made with Svelte.
func (t *Target) frontend() (built, svelte bool, err error) {
	b, err := os.ReadFile(filepath.Join(t.Dir, "web", "package.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return false, false, fmt.Errorf("web/package.json: %w", err)
	}
	return true, pkg.Dependencies["svelte"] != "" || pkg.DevDependencies["svelte"] != "", nil
}

// name is the module's path in tegel, such as modules/sse.
func (m ModuleSource) name() string { return strings.TrimPrefix(m.Path, tegelPrefix) }

// browserFiles lists the module's files for any frontend, and its
// components, which are in folders of their own.
func (m ModuleSource) browserFiles() (files, components []browserFile, err error) {
	dir := filepath.Join(m.Dir, "browser")
	for _, pattern := range []string{"*.d.ts", "*.js"} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, nil, err
		}
		for _, src := range found {
			files = append(files, browserFile{name: filepath.Base(src), src: src})
		}
	}
	for _, pattern := range []string{"*.css", "*.svelte", "*.ts"} {
		found, err := filepath.Glob(filepath.Join(dir, "*", pattern))
		if err != nil {
			return nil, nil, err
		}
		for _, src := range found {
			if strings.HasSuffix(src, ".test.ts") {
				continue
			}
			components = append(components, browserFile{name: filepath.Base(filepath.Dir(src)) + "/" + filepath.Base(src), src: src})
		}
	}
	slices.SortFunc(components, func(a, b browserFile) int { return strings.Compare(a.name, b.name) })
	return files, components, nil
}

// copyBrowserFile writes the module's file f, unless the service has it or
// has edited it.
func (t *Target) copyBrowserFile(mod ModuleSource, f browserFile, done *BrowserFiles) error {
	code, err := os.ReadFile(f.src)
	if err != nil {
		return err
	}
	name := browserDir + "/" + f.name
	old, err := os.ReadFile(filepath.Join(t.Dir, filepath.FromSlash(name)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		switch c := readBrowserCopy(old); {
		case c.hash == sum(code):
			return nil
		case !c.untouched:
			done.Edited = append(done.Edited, name)
			return nil
		}
	}
	return t.writeBrowserFile(name, slices.Concat([]byte(browserHead(mod, name, code)), code), done)
}

// removeBrowserFiles removes the service's copies of files that mod had and
// that are not among its files now.
func (t *Target) removeBrowserFiles(mod ModuleSource, files []browserFile, done *BrowserFiles) error {
	have := map[string]bool{}
	for _, f := range files {
		have[browserDir+"/"+f.name] = true
	}
	for _, pattern := range []string{"*", "*/*"} {
		found, err := fs.Glob(os.DirFS(t.Dir), browserDir+"/"+pattern)
		if err != nil {
			return err
		}
		for _, name := range found {
			full := filepath.Join(t.Dir, filepath.FromSlash(name))
			if info, err := os.Lstat(full); err != nil || !info.Mode().IsRegular() || have[name] {
				continue
			}
			b, err := os.ReadFile(full) //nolint:gosec // in the service's web/src/tegel
			if err != nil {
				return err
			}
			c := readBrowserCopy(b)
			switch {
			case c.module != mod.name(): // the service's own, or another module's
			case !c.untouched:
				done.Orphans = append(done.Orphans, name)
			default:
				if err := os.Remove(full); err != nil {
					return err
				}
				done.Removed = append(done.Removed, name)
			}
		}
	}
	return nil
}

// startTheme writes the service's theme.css if it has none.
func (t *Target) startTheme(mod ModuleSource, done *BrowserFiles) error {
	if _, err := os.Stat(filepath.Join(t.Dir, filepath.FromSlash(themeFile))); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b, err := os.ReadFile(filepath.Join(mod.Dir, "starter", "theme.css"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return t.writeBrowserFile(themeFile, b, done)
}

func (t *Target) writeBrowserFile(name string, b []byte, done *BrowserFiles) error {
	out := filepath.Join(t.Dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(out), DirMode); err != nil {
		return err
	}
	if err := os.WriteFile(out, b, FileMode(name)); err != nil { //nolint:gosec // in the service's web/src, under a name from a tegel module
		return err
	}
	done.Written = append(done.Written, name)
	return nil
}

// browserHead is the first line of a copy, as a comment of its language.
func browserHead(mod ModuleSource, name string, code []byte) string {
	version := mod.Version
	if version == "" {
		version = "(local)"
	}
	start, end := "//", ""
	switch filepath.Ext(name) {
	case ".css":
		start, end = "/*", " */"
	case ".svelte":
		start, end = "<!--", " -->"
	}
	return fmt.Sprintf("%s From tegel %s %s. Don't edit: `tegel sync` updates it. sha256:%s%s\n", start, mod.name(), version, sum(code), end)
}

// browserCopy is what a file in a service says about where it came from.
type browserCopy struct {
	// module is empty if tegel didn't write the file.
	module string
	// hash is that of its code now.
	hash string
	// untouched means the code is as tegel wrote it.
	untouched bool
}

func readBrowserCopy(file []byte) browserCopy {
	head, code, _ := bytes.Cut(file, []byte("\n"))
	c := browserCopy{hash: sum(code)}
	if m := browserHeadRE.FindSubmatch(bytes.TrimSuffix(head, []byte("\r"))); m != nil {
		c.module, c.untouched = string(m[1]), string(m[2]) == c.hash
	}
	return c
}

// sum is the hash of code whatever line endings Git checked it out with.
func sum(code []byte) string {
	s := sha256.Sum256(bytes.ReplaceAll(code, []byte("\r\n"), []byte("\n")))
	return hex.EncodeToString(s[:])
}
