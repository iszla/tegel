package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestViewPrefsArePerUser(t *testing.T) {
	e := start(t)
	if got, err := e.tr.ViewPrefs(e.as("anna"), "list"); err != nil || got != "" {
		t.Fatalf("unset: %q %v", got, err)
	}
	e.must(e.tr.SetViewPrefs(e.as("anna"), "list", `{"columns":["key","title"]}`))
	e.must(e.tr.SetViewPrefs(e.as("anna"), "list", `{"columns":["key"]}`))
	if got, _ := e.tr.ViewPrefs(e.as("anna"), "list"); got != `{"columns":["key"]}` {
		t.Fatalf("anna: %q", got)
	}
	if got, _ := e.tr.ViewPrefs(e.as("olle"), "list"); got != "" {
		t.Fatalf("olle sees anna's: %q", got)
	}
	for name, c := range map[string][2]string{
		"bad view": {"List!", "{}"},
		"not json": {"list", "{"},
		"too big":  {"list", `"` + string(make([]byte, 20000)) + `"`},
	} {
		if err := e.tr.SetViewPrefs(e.as("anna"), c[0], c[1]); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
