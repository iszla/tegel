package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	poText   = regexp.MustCompile(`(?m)^(msgctxt|msgid|msgstr) ((?:"(?:[^"\\]|\\.)*"\n?)+)`)
	poQuoted = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
)

// TestKitTextsAgree fails when two kits translate the same English text
// differently. A service with both has one catalog in the browser, so one
// would show the other's words. Give one of them a context, such as
// <Trans context="a task">Due</Trans>.
func TestKitTextsAgree(t *testing.T) {
	files, err := filepath.Glob("../../kits/*/web/src/*/locales/sv.po")
	if err != nil {
		t.Fatal(err)
	}
	type from struct{ kit, text string }
	seen := map[[2]string]from{}
	for _, file := range files {
		parts := strings.Split(filepath.ToSlash(file), "/")
		kit := parts[3]
		if parts[6] != kit {
			continue // a synced copy
		}
		b, err := os.ReadFile(file) //nolint:gosec // our own files
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		for block := range strings.SplitSeq(string(b), "\n\n") {
			got := map[string]string{}
			for _, m := range poText.FindAllStringSubmatch(block, -1) {
				for _, q := range poQuoted.FindAllStringSubmatch(m[2], -1) {
					got[m[1]] += q[1]
				}
			}
			if got["msgid"] == "" || got["msgstr"] == "" {
				continue
			}
			key := [2]string{got["msgctxt"], got["msgid"]}
			if old, ok := seen[key]; ok && old.text != got["msgstr"] {
				t.Errorf("%q (context %q) is %q in %s and %q in %s", key[1], key[0], old.text, old.kit, got["msgstr"], kit)
			} else if !ok {
				seen[key] = from{kit, got["msgstr"]}
			}
		}
	}
	if len(seen) < 1000 {
		t.Fatalf("found only %d texts", len(seen))
	}
}
