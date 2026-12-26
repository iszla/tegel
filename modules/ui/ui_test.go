package ui_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/ui"
)

func TestCSSIsTheComponentsLook(t *testing.T) {
	for _, want := range []string{"@layer ui {", "--accent:", ".ui-button {"} {
		if !strings.Contains(ui.CSS, want) {
			t.Errorf("CSS has no %q", want)
		}
	}
}

// TestComponents runs the components' own tests in Node. They need their
// dependencies: `npm ci` in modules/ui.
func TestComponents(t *testing.T) {
	if _, err := os.Stat("node_modules"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("run npm ci in modules/ui first")
		}
		t.Skip("run npm ci in modules/ui to test the components")
	}
	for _, script := range []string{"check", "test"} {
		if out, err := exec.CommandContext(t.Context(), "npm", "run", script).CombinedOutput(); err != nil { //nolint:gosec // the two above
			t.Errorf("npm run %s: %v\n%s", script, err, out)
		}
	}
}
