package main

import (
	"os/exec"
	"strings"
	"testing"
)

// A service builds everything that the modules it uses import. These are
// the modules others are not to bring along: a small interface does.
func TestModulesDontBringWhatTheyCanDoWithout(t *testing.T) {
	const modules = "github.com/iszla/tegel/modules/"
	for mod, without := range map[string][]string{
		"authz":              {"audit"},
		"webhooks":           {"audit", "authz"},
		"webhooks/signature": {""},
	} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "./modules/"+mod)
		cmd.Dir = "../.."
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", mod, err)
		}
		for path := range strings.FieldsSeq(string(out)) {
			for _, w := range without {
				if path != modules+mod && strings.HasPrefix(path, modules+w) {
					t.Errorf("modules/%s imports %s", mod, path)
				}
			}
		}
	}
}
