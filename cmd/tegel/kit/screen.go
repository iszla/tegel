package kit

import (
	"fmt"
	"strings"
)

// Screen is a kit's frontend: a React component under web/src, loaded
// lazily, and only on the paths it serves.
type Screen struct {
	// Comment says where the screen is, e.g. "The tracker at /tracker".
	Comment string `yaml:"comment"`
	// Component is the name the module at From exports.
	Component string `yaml:"component"`
	// From is the module, relative to web/src/App.tsx: "./tracker".
	From string `yaml:"from"`
	// Path is a JavaScript regexp (without slashes) matched against
	// window.location.pathname.
	Path string `yaml:"path"`
}

// Const is the top-level declaration of the lazily loaded component.
func (s Screen) Const() string {
	return fmt.Sprintf("const %s = lazy(() => import(%q).then((m) => ({ default: m.%s })));", s.Component, s.From, s.Component)
}

// Route is the code for the start of App(), before any hook: it renders
// the screen on its paths. Every line starts with indent.
func (s Screen) Route(indent string) string {
	var lines []string
	if s.Comment != "" {
		lines = append(lines, "// "+s.Comment)
	}
	lines = append(lines,
		fmt.Sprintf("if (/%s/.test(window.location.pathname)) {", s.Path),
		"  return (",
		"    <Suspense fallback={<p>Loading…</p>}>",
		fmt.Sprintf("      <%s />", s.Component),
		"    </Suspense>",
		"  );",
		"}",
	)
	return indent + strings.Join(lines, "\n"+indent)
}
