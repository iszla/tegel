package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The kits' frontends run with the browser files of this checkout's modules.
func TestKitsHaveTheModulesBrowserFiles(t *testing.T) {
	kits, err := filepath.Glob("../../kits/*/go.mod")
	if err != nil || len(kits) == 0 {
		t.Fatalf("%v %v", kits, err)
	}
	checked := 0
	for _, gomod := range kits {
		b, err := os.ReadFile(gomod)
		if err != nil {
			t.Fatal(err)
		}
		for mod, pattern := range map[string]string{"live": "live.*", "sse": "sse.*", "ui": "ui/*"} {
			if !strings.Contains(string(b), "github.com/iszla/tegel/modules/"+mod+" v") {
				continue
			}
			files, err := filepath.Glob("../../modules/" + mod + "/browser/" + pattern)
			if err != nil || len(files) == 0 {
				t.Fatalf("%s: %v %v", mod, files, err)
			}
			for _, f := range files {
				if strings.Contains(f, ".test.") {
					continue
				}
				want, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				name := filepath.Join(filepath.Dir(gomod), "web", "src", "tegel", filepath.Base(f))
				if mod == "ui" {
					name = filepath.Join(filepath.Dir(gomod), "web", "src", "tegel", "ui", filepath.Base(f))
				}
				got, _ := os.ReadFile(name)
				if _, code, _ := bytes.Cut(got, []byte("\n")); !bytes.Equal(code, want) {
					t.Errorf("%s is stale or missing: run task kits:sync", name)
				}
				checked++
			}
		}
	}
	if checked == 0 {
		t.Error("no kit uses them?")
	}
}
