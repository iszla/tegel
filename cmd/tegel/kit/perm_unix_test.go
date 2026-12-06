//go:build unix

package kit_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

// Kit files are source the service owns: readable like any file the
// developer creates, so they can be mounted into containers or shared.
func TestAddWritesFilesWithTheUsualPermissions(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0o022))
	k, _ := load(t).Get("greet")
	dir := service(t, "v0.3.0", greetModules, "V1__init.sql")
	tg, _ := kit.Open(dir)
	if err := tg.Add("v0.9.0", k); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{
		"internal/greet/greet.go":       0o644,
		"internal/greet":                os.ModeDir | 0o755,
		"migrations/V2__greet_init.sql": 0o644,
		".tegel/kits.json":              0o644,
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
