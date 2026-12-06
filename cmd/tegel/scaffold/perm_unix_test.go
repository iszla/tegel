//go:build unix

package scaffold_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

// Generated files get the permissions of any file the developer creates,
// so they can be mounted into containers; scripts are executable.
func TestWriteUsesTheUsualPermissions(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0o022))
	dir := t.TempDir()
	if err := scaffold.Write(dir, map[string][]byte{"main.go": nil, "scripts/install.sh": nil}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{
		"main.go":            0o644,
		"scripts":            os.ModeDir | 0o755,
		"scripts/install.sh": 0o755,
	} {
		fi, err := os.Stat(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode() != want {
			t.Errorf("%s: mode %v, want %v", p, fi.Mode(), want)
		}
	}
}
