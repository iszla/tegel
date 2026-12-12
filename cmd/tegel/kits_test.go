package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"strings"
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

// TestRequiredKitsMatchSource fails when a kit changed without `task
// kits:sync`, or when somebody edited its copy in another kit's folder.
func TestRequiredKitsMatchSource(t *testing.T) {
	src := os.DirFS("../../kits")
	set, err := kit.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range set.IDs() {
		v, err := set.Vendored(id)
		if err != nil {
			t.Fatal(err)
		}
		for p, want := range v.Files {
			if got, err := fs.ReadFile(src, id+"/"+p); err != nil || !bytes.Equal(got, want) {
				t.Errorf("kits/%s/%s differs from the kit it is a copy of: change that one and run task kits:sync", id, p)
			}
		}
		for _, dir := range v.Paths {
			err := fs.WalkDir(src, id+"/"+dir, func(p string, e fs.DirEntry, err error) error {
				if err != nil || e.IsDir() {
					return err
				}
				if _, ok := v.Files[strings.TrimPrefix(p, id+"/")]; !ok {
					t.Errorf("kits/%s is not in the kit it is a copy of: run task kits:sync", p)
				}
				return nil
			})
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
		}
	}
}
