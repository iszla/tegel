// Command kitsync copies the kits each kit requires and the modules' browser
// files into its folder, and exports all kits into the CLI's _kits directory:
// go run ./internal/kitsync ../../kits _kits
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: kitsync <kits dir> <_kits dir>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "kitsync:", err)
		os.Exit(1)
	}
}

func run(src, dst string) error {
	set, err := kit.Load(os.DirFS(src))
	if err != nil {
		return err
	}
	if err := vendor(set, src); err != nil {
		return err
	}
	if err := browserFiles(set, src); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst) // every write stays inside dst
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := root.RemoveAll(e.Name()); err != nil {
				return err
			}
		}
	}
	for _, id := range set.IDs() {
		k, _ := set.Get(id)
		files, err := k.Export()
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		for p, b := range files {
			if err := write(root, filepath.Join(id, filepath.FromSlash(p)), b); err != nil {
				return err
			}
		}
		fmt.Println("exported", id)
	}
	return nil
}

// vendor replaces the copies of required kits in each kit's folder.
func vendor(set *kit.Set, src string) error {
	root, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, id := range set.IDs() {
		v, err := set.Vendored(id)
		if err != nil {
			return err
		}
		for _, p := range v.Paths {
			if err := root.RemoveAll(filepath.Join(id, filepath.FromSlash(p))); err != nil {
				return err
			}
		}
		for p, b := range v.Files {
			if err := write(root, filepath.Join(id, filepath.FromSlash(p)), b); err != nil {
				return err
			}
		}
		if len(v.Files) > 0 {
			fmt.Println("copied required kits into", id)
		}
	}
	return nil
}

// browserFiles puts the modules' browser files into each kit's own frontend,
// as `tegel sync` does in a service.
func browserFiles(set *kit.Set, src string) error {
	repo := filepath.Join(src, "..")
	folders, err := filepath.Glob(filepath.Join(repo, "modules", "*", "browser"))
	if err != nil {
		return err
	}
	for _, id := range set.IDs() {
		dir := filepath.Join(src, id)
		t, err := kit.Open(dir)
		if err != nil {
			return err
		}
		gomod, err := os.ReadFile(filepath.Join(dir, "go.mod")) //nolint:gosec // a kit of this repo
		if err != nil {
			return err
		}
		var mods []kit.ModuleSource
		for _, f := range folders {
			mod := filepath.Dir(f)
			path := catalog.TegelRepo + "/modules/" + filepath.Base(mod)
			if strings.Contains(string(gomod), path+" v") {
				mods = append(mods, kit.ModuleSource{Path: path, Dir: mod})
			}
		}
		files, err := t.SyncBrowserFiles(mods)
		if err != nil {
			return err
		}
		if edited := slices.Concat(files.Edited, files.Orphans); len(edited) > 0 {
			return fmt.Errorf("%s: %v were edited: change them in their module", id, edited)
		}
		if changed := slices.Concat(files.Written, files.Removed); len(changed) > 0 {
			fmt.Println("wrote or removed", changed, "in", id)
		}
	}
	return nil
}

func write(root *os.Root, name string, b []byte) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	return root.WriteFile(name, b, 0o600)
}
