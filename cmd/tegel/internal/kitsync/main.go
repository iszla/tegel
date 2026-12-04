// Command kitsync exports the repo's kits into the CLI's _kits directory:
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
			full := filepath.Join(id, filepath.FromSlash(p))
			if err := root.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return err
			}
			if err := root.WriteFile(full, b, 0o600); err != nil {
				return err
			}
		}
		fmt.Println("exported", id)
	}
	return nil
}
