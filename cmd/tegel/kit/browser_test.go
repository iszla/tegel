package kit_test

import (
	"os"
	"path/filepath"
	"reflect"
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
		got, err := tg.SyncBrowserFiles([]kit.ModuleSource{m, {Path: "github.com/iszla/tegel/core", Dir: t.TempDir()}})
		if err != nil || strings.Join(got.Written, " ") != written || strings.Join(got.Edited, " ") != edited {
			t.Fatalf("%+v, %v; want %q written and %q edited", got, err, written, edited)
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
	got, err := tg.SyncBrowserFiles([]kit.ModuleSource{sseModule(t, "v0.1.0", "x\n"), uiModule(t, map[string]string{"A.svelte": "a\n"})})
	if err != nil || !reflect.DeepEqual(got, kit.BrowserFiles{}) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "web")); err == nil {
		t.Error("web/ was created")
	}
}

// uiModule has components, with the contents of files by their names.
func uiModule(t *testing.T, files map[string]string) kit.ModuleSource {
	t.Helper()
	dir := t.TempDir()
	for name, code := range files {
		write(t, dir, "browser/ui/"+name, code)
	}
	write(t, dir, "starter/theme.css", ":root {}\n")
	return kit.ModuleSource{Path: "github.com/iszla/tegel/modules/ui", Dir: dir, Version: "v0.1.0"}
}

func svelteService(t *testing.T) (string, *kit.Target) {
	t.Helper()
	dir := service(t, "v0.9.0", nil)
	write(t, dir, "web/package.json", `{"devDependencies": {"svelte": "^5.63.0"}}`)
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, tg
}

func TestSyncComponents(t *testing.T) {
	dir, tg := svelteService(t)
	sync := func(files map[string]string, want kit.BrowserFiles) {
		t.Helper()
		got, err := tg.SyncBrowserFiles([]kit.ModuleSource{uiModule(t, files)})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
		}
	}
	file := func(name string) string { return "web/src/tegel/ui/" + name }
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "web/src", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	files := map[string]string{"Button.svelte": "<b>\n", "load.svelte.ts": "load\n", "tegel.css": "@layer ui {}\n", "Old.svelte": "old\n", "Older.svelte": "older\n", "a.test.ts": "no\n"}
	sync(files, kit.BrowserFiles{Written: []string{file("Button.svelte"), file("Old.svelte"), file("Older.svelte"), file("load.svelte.ts"), file("tegel.css"), "web/src/theme.css"}})
	// Each has a comment of its own language, and then its code.
	for name, comment := range map[string][2]string{"Button.svelte": {"<!-- ", " -->"}, "load.svelte.ts": {"// ", ""}, "tegel.css": {"/* ", " */"}} {
		head, code, _ := strings.Cut(read("tegel/ui/"+name), "\n")
		if code != files[name] || !strings.HasPrefix(head, comment[0]+"From tegel modules/ui v0.1.0.") || !strings.HasSuffix(head, comment[1]) {
			t.Errorf("%s: %q %q", name, head, code)
		}
	}
	// The theme is the service's: as it came, without a word about tegel sync.
	if read("theme.css") != ":root {}\n" {
		t.Errorf("theme: %q", read("theme.css"))
	}
	sync(files, kit.BrowserFiles{})

	// tegel changes one and drops two, of which the service has edited one.
	write(t, dir, "web/src/theme.css", ":root { --accent: red; }\n")
	write(t, dir, "web/src/tegel/ui/Older.svelte", read("tegel/ui/Older.svelte")+"mine\n")
	write(t, dir, "web/src/tegel/ui/Mine.svelte", "the service's own\n")
	files["tegel.css"] = "@layer ui { a {} }\n"
	delete(files, "Old.svelte")
	delete(files, "Older.svelte")
	sync(files, kit.BrowserFiles{Written: []string{file("tegel.css")}, Removed: []string{file("Old.svelte")}, Orphans: []string{file("Older.svelte")}})
	if _, err := os.Stat(filepath.Join(dir, file("Old.svelte"))); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if read("tegel/ui/Mine.svelte") != "the service's own\n" || read("theme.css") != ":root { --accent: red; }\n" {
		t.Error("the service's own files were changed")
	}

	// Another module's files, and those of one that isn't built in any more, stay.
	if got, err := tg.SyncBrowserFiles([]kit.ModuleSource{sseModule(t, "v0.1.0", "x\n")}); err != nil || got.Removed != nil || got.Orphans != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

// Line endings that Git changed are no edit, whatever the comment is.
func TestSyncComponentsWithOtherLineEndings(t *testing.T) {
	dir, tg := svelteService(t)
	if _, err := tg.SyncBrowserFiles([]kit.ModuleSource{uiModule(t, map[string]string{"A.svelte": "a\n", "B.svelte": "b\n", "c.css": "c\n"})}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.svelte", "B.svelte", "c.css"} {
		b, err := os.ReadFile(filepath.Join(dir, "web/src/tegel/ui", name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, "web/src/tegel/ui/"+name, strings.ReplaceAll(string(b), "\n", "\r\n"))
	}
	got, err := tg.SyncBrowserFiles([]kit.ModuleSource{uiModule(t, map[string]string{"A.svelte": "new\n", "c.css": "c\n"})})
	want := kit.BrowserFiles{Written: []string{"web/src/tegel/ui/A.svelte"}, Removed: []string{"web/src/tegel/ui/B.svelte"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
	}
}

// A service with another framework can use the module for its CSS alone.
func TestComponentsNeedSvelte(t *testing.T) {
	dir := service(t, "v0.9.0", nil)
	write(t, dir, "web/package.json", `{"dependencies": {"react": "19"}}`)
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tg.SyncBrowserFiles([]kit.ModuleSource{sseModule(t, "v0.1.0", "x\n"), uiModule(t, map[string]string{"A.svelte": "a\n"})})
	want := kit.BrowserFiles{Written: []string{"web/src/tegel/sse.d.ts", "web/src/tegel/sse.js"}, NeedSvelte: []string{"modules/ui"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
	}
}

// Two modules may not bring the same file.
func TestBrowserFileNamesAreUnique(t *testing.T) {
	var names []string
	for _, pattern := range []string{"*.js", "*.ts", "*/*"} {
		files, err := filepath.Glob("../../../modules/*/browser/" + pattern)
		if err != nil || len(files) < 2 {
			t.Fatalf("%v %v", files, err)
		}
		for _, f := range files {
			_, name, _ := strings.Cut(filepath.ToSlash(f), "/browser/")
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if got := slices.Compact(slices.Clone(names)); len(got) != len(names) {
		t.Errorf("%v", names)
	}
}
