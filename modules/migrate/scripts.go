package migrate

import (
	"bytes"
	"cmp"
	"fmt"
	"hash/crc32"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	versionedRE  = regexp.MustCompile(`^V(\d+(?:[._]\d+)*)__(.+)\.sql$`)
	repeatableRE = regexp.MustCompile(`^R__(.+)\.sql$`)
)

// version is a dotted numeric version; trailing zeros are insignificant.
type version []int

func parseVersion(s string) (version, error) {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '_' })
	v := make(version, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("invalid version %q", s)
		}
		v = append(v, n)
	}
	for len(v) > 1 && v[len(v)-1] == 0 {
		v = v[:len(v)-1]
	}
	if len(v) == 0 {
		return nil, fmt.Errorf("invalid version %q", s)
	}
	return v, nil
}

func (v version) String() string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

func (v version) compare(o version) int {
	for i := range max(len(v), len(o)) {
		var a, b int
		if i < len(v) {
			a = v[i]
		}
		if i < len(o) {
			b = o[i]
		}
		if c := cmp.Compare(a, b); c != 0 {
			return c
		}
	}
	return 0
}

type script struct {
	name        string  // file name, e.g. V1__create_todo.sql
	version     version // nil for repeatable scripts
	description string
	sql         string
	checksum    int64
}

func (s script) repeatable() bool { return s.version == nil }

// loadScripts reads every .sql file in fsys (recursively).
func loadScripts(fsys fs.FS) ([]script, error) {
	var scripts []script
	var errs []error
	seen := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Ext(p) != ".sql" {
			return nil
		}
		name := path.Base(p)
		s := script{name: name}
		switch {
		case versionedRE.MatchString(name):
			m := versionedRE.FindStringSubmatch(name)
			if s.version, err = parseVersion(m[1]); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", p, err))
				return nil
			}
			s.description = strings.ReplaceAll(m[2], "_", " ")
			key := "V" + s.version.String()
			if other, dup := seen[key]; dup {
				errs = append(errs, fmt.Errorf("duplicate migration version %s: %s and %s", s.version, other, name))
				return nil
			}
			seen[key] = name
		case repeatableRE.MatchString(name):
			s.description = strings.ReplaceAll(repeatableRE.FindStringSubmatch(name)[1], "_", " ")
			key := "R" + s.description
			if other, dup := seen[key]; dup {
				errs = append(errs, fmt.Errorf("duplicate repeatable migration %q: %s and %s", s.description, other, name))
				return nil
			}
			seen[key] = name
		default:
			errs = append(errs, fmt.Errorf("%s: migration names must look like V1__description.sql or R__description.sql", p))
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		s.sql, s.checksum = normalize(raw)
		scripts = append(scripts, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, joinErrors(errs)
	}
	slices.SortFunc(scripts, func(a, b script) int {
		switch {
		case a.repeatable() != b.repeatable():
			if a.repeatable() {
				return 1
			}
			return -1
		case a.repeatable():
			return strings.Compare(a.description, b.description)
		default:
			return a.version.compare(b.version)
		}
	})
	return scripts, nil
}

// normalize strips a BOM and CRLF line endings so checksums are stable
// across editors and operating systems.
func normalize(raw []byte) (string, int64) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	return string(raw), int64(crc32.ChecksumIEEE(raw))
}
