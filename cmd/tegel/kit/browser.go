package kit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

var browserHeadRE = regexp.MustCompile(`^// .* sha256:([0-9a-f]{64})$`)

// SyncBrowserFiles writes the browser files of mods (browser/*.js and their
// types) to web/src/tegel, in a service whose frontend is built. Unlike
// migrations they change between versions, so a copy that is out of date is
// replaced. One that was edited, which its first line tells, is left alone.
// It returns the files written and those left because they were edited, as
// slash paths in the service.
func (t *Target) SyncBrowserFiles(mods []ModuleSource) (written, edited []string, err error) {
	if _, err := os.Stat(filepath.Join(t.Dir, "web", "package.json")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	for _, mod := range mods {
		for _, pattern := range []string{"*.d.ts", "*.js"} {
			files, err := filepath.Glob(filepath.Join(mod.Dir, "browser", pattern))
			if err != nil {
				return written, edited, err
			}
			for _, file := range files {
				name := browserDir + "/" + filepath.Base(file)
				code, err := os.ReadFile(file) //nolint:gosec // a tegel module's own file
				if err != nil {
					return written, edited, err
				}
				out := filepath.Join(t.Dir, filepath.FromSlash(name))
				old, err := os.ReadFile(out) //nolint:gosec // in the service's web/src/tegel
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return written, edited, err
				}
				if err == nil {
					switch current, untouched := browserCopy(old); {
					case current == sum(code):
						continue
					case !untouched:
						edited = append(edited, name)
						continue
					}
				}
				if err := os.MkdirAll(filepath.Dir(out), DirMode); err != nil {
					return written, edited, err
				}
				if err := os.WriteFile(out, slices.Concat([]byte(browserHead(mod, code)), code), FileMode(name)); err != nil { //nolint:gosec // see above
					return written, edited, err
				}
				written = append(written, name)
			}
		}
	}
	return written, edited, nil
}

func browserHead(mod ModuleSource, code []byte) string {
	version := mod.Version
	if version == "" {
		version = "(local)"
	}
	return fmt.Sprintf("// From tegel %s %s. Don't edit: `tegel sync` updates it. sha256:%s\n", strings.TrimPrefix(mod.Path, tegelPrefix), version, sum(code))
}

// browserCopy returns the hash of the code in a service's copy, and whether
// it is as tegel wrote it.
func browserCopy(file []byte) (hash string, untouched bool) {
	head, code, _ := bytes.Cut(file, []byte("\n"))
	hash = sum(code)
	m := browserHeadRE.FindSubmatch(bytes.TrimSuffix(head, []byte("\r")))
	return hash, m != nil && string(m[1]) == hash
}

// sum is the hash of code whatever line endings Git checked it out with.
func sum(code []byte) string {
	s := sha256.Sum256(bytes.ReplaceAll(code, []byte("\r\n"), []byte("\n")))
	return hex.EncodeToString(s[:])
}
