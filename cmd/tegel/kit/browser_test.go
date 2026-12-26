package kit_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

func sseModule(t *testing.T, version, code string) kit.ModuleSource {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "browser/sse.js", code)
	write(t, dir, "browser/sse.d.ts", "export {};\n")
	write(t, dir, "browser/sse.test.mjs", "// not for services\n")
	return kit.ModuleSource{Path: "github.com/iszla/tegel/modules/sse", Dir: dir, Version: version}
}

func TestSyncBrowserFiles(t *testing.T) {
	dir := service(t, "v0.9.0", nil)
	write(t, dir, "web/package.json", "{}\n")
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sync := func(m kit.ModuleSource, written, edited string) {
		t.Helper()
		w, e, err := tg.SyncBrowserFiles([]kit.ModuleSource{m, {Path: "github.com/iszla/tegel/core", Dir: t.TempDir()}})
		if err != nil || strings.Join(w, " ") != written || strings.Join(e, " ") != edited {
			t.Fatalf("written %v, edited %v, %v; want %q and %q", w, e, err, written, edited)
		}
	}
	js := filepath.Join(dir, "web", "src", "tegel", "sse.js")
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(js)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	const both = "web/src/tegel/sse.d.ts web/src/tegel/sse.js"
	sync(sseModule(t, "v0.1.0", "one();\n"), both, "")
	head, code, _ := strings.Cut(read(), "\n")
	if code != "one();\n" || !strings.HasPrefix(head, "// ") || !strings.Contains(head, "modules/sse v0.1.0") || !strings.Contains(head, "tegel sync") {
		t.Fatalf("got %q", read())
	}
	if entries, _ := os.ReadDir(filepath.Dir(js)); len(entries) != 2 {
		t.Errorf("tests were copied: %v", entries)
	}

	sync(sseModule(t, "v0.2.0", "one();\n"), "", "") // nothing changed but the version
	if !strings.Contains(read(), "v0.1.0") {
		t.Error("rewritten for nothing")
	}
	sync(sseModule(t, "v0.3.0", "two();\n"), "web/src/tegel/sse.js", "")

	// Git may check files out with other line endings. That is no edit.
	write(t, dir, "web/src/tegel/sse.js", strings.ReplaceAll(read(), "\n", "\r\n"))
	sync(sseModule(t, "v0.3.0", "two();\n"), "", "")
	sync(sseModule(t, "v0.4.0", "three();\n"), "web/src/tegel/sse.js", "")

	edited := strings.Replace(read(), "three", "mine", 1)
	write(t, dir, "web/src/tegel/sse.js", edited)
	sync(sseModule(t, "v0.5.0", "four();\n"), "", "web/src/tegel/sse.js")
	if read() != edited {
		t.Error("the edited file was changed")
	}
	// A file of the service's own that happens to be there.
	write(t, dir, "web/src/tegel/sse.js", "own();\n")
	sync(sseModule(t, "v0.5.0", "four();\n"), "", "web/src/tegel/sse.js")
}

// Without a frontend build, the service serves the files from the module.
func TestBrowserFilesNeedAFrontendBuild(t *testing.T) {
	dir := service(t, "v0.9.0", nil)
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, e, err := tg.SyncBrowserFiles([]kit.ModuleSource{sseModule(t, "v0.1.0", "x\n")})
	if err != nil || len(w)+len(e) != 0 {
		t.Fatalf("%v %v %v", w, e, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "web")); err == nil {
		t.Error("web/ was created")
	}
}

// Two modules may not bring a file with the same name.
func TestBrowserFileNamesAreUnique(t *testing.T) {
	var names []string
	files, err := filepath.Glob("../../../modules/*/browser/*.js")
	if err != nil || len(files) < 2 {
		t.Fatalf("%v %v", files, err)
	}
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	slices.Sort(names)
	if got := slices.Compact(slices.Clone(names)); len(got) != len(names) {
		t.Errorf("%v", names)
	}
}
