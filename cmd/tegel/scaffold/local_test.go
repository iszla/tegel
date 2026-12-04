package scaffold_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

func TestLocalModulesReadsGoWorkAndSkipsNonLibraries(t *testing.T) {
	root := t.TempDir()
	work := "go 1.27\n\nuse (\n\t./core\n\t./tegeltest\n\t./modules/db/sqlite\n\t./tools/repo\n\t./examples/todo\n\t./kits/blog\n\t./cmd/tegel\n)\n"
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte(work), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := scaffold.LocalModules(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"core", "modules/db/sqlite", "tegeltest"}; !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if _, err := scaffold.LocalModules(t.TempDir()); err == nil {
		t.Fatal("expected error without go.work")
	}
}
