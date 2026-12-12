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
	// Areas says that the component shows other kits' areas (ADR-0024).
	Areas bool `yaml:"areas"`
}

// Area is what a kit adds to a screen with areas, the workspace, instead
// of having its own screen.
type Area struct {
	// Export is the name the module at From exports.
	Export string `yaml:"export"`
	// From is the module, relative to web/src/App.tsx: "./customers".
	From string `yaml:"from"`
}

// load is the code that imports the area.
func (a Area) load() string {
	return fmt.Sprintf("import(%q).then((m) => m.%s)", a.From, a.Export)
}

// Const is the top-level declaration of the lazily loaded component, with
// the areas it shows.
func (s Screen) Const(areas ...Area) string {
	if s.Areas {
		loads := []string{fmt.Sprintf("import(%q),", s.From)}
		for _, a := range areas {
			loads = append(loads, a.load()+",")
		}
		return fmt.Sprintf(`const %[1]s = lazy(async () => {
  const [{ %[1]s }, ...areas] = await Promise.all([
    %[2]s
  ]);
  return { default: () => <%[1]s areas={areas} /> };
});`, s.Component, strings.Join(loads, "\n    "))
	}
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
