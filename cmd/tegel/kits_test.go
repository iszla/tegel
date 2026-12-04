package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

// TestEmbeddedKitsMatchSource fails when kits/ changed without `task
// kits:sync`, so the CLI never ships a stale kit.
func TestEmbeddedKitsMatchSource(t *testing.T) {
	src := os.DirFS("../../kits")
	if _, err := fs.Stat(src, "."); errors.Is(err, fs.ErrNotExist) {
		src = os.DirFS(t.TempDir()) // no kits yet: nothing may be embedded
	}
	set, err := kit.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{}
	for _, id := range set.IDs() {
		k, _ := set.Get(id)
		files, err := k.Export()
		if err != nil {
			t.Fatal(err)
		}
		for p, b := range files {
			want[id+"/"+p] = b
		}
	}
	got := map[string][]byte{}
	err = fs.WalkDir(kitsFS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || p == ".gitkeep" {
			return err
		}
		got[p], err = fs.ReadFile(kitsFS(), p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, b := range want {
		if g, ok := got[p]; !ok || !bytes.Equal(g, b) {
			t.Errorf("%s is stale or missing in _kits: run task kits:sync", p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("_kits/%s is not in kits/: run task kits:sync", p)
		}
	}
}
