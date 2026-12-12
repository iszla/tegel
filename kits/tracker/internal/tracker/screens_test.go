package tracker

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The screens hide what the caller may not do, by the permissions' names. A
// name nobody has would hide a page from everyone.
func TestScreensKnowThePermissions(t *testing.T) {
	known := map[string]bool{PermView: true, PermCreate: true, PermEdit: true, PermManage: true, PermCreateProject: true, PermAdmin: true, PermFieldView: true}
	files, err := filepath.Glob("../../web/src/tracker/*.ts*")
	if err != nil || len(files) == 0 {
		t.Skip("no screens here")
	}
	used := regexp.MustCompile(`(?:can\(|perm: |const \w+ = )"(tracker\.[a-z._]+)"`)
	found := 0
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range used.FindAllSubmatch(text, -1) {
			found++
			if !known[string(m[1])] {
				t.Errorf("%s asks for %s, which no role has", filepath.Base(f), m[1])
			}
		}
	}
	if found == 0 {
		t.Error("found no permissions in the screens")
	}
}
