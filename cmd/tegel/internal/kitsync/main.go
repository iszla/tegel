// Command kitsync copies the kits each kit requires into its folder, and
// exports all kits into the CLI's _kits directory:
// go run ./internal/kitsync ../../kits _kits
package main

import (
	"fmt"
	"os"
	"path/filepath"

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

func write(root *os.Root, name string, b []byte) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	return root.WriteFile(name, b, 0o600)
}
