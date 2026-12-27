package kit

import (
	"fmt"
	"strings"
)

// Screen is a kit's frontend: a Svelte component under web/src, loaded only
// on the paths it serves, in place of the service's own app.
type Screen struct {
	// Comment says where the screen is, e.g. "The tracker at /tracker".
	Comment string `yaml:"comment"`
	// Component is the name the module at From exports.
	Component string `yaml:"component"`
	// From is the module, relative to web/src/main.ts: "./tracker".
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
	// From is the module, relative to web/src/main.ts: "./customers".
	From string `yaml:"from"`
}

// load is the code that imports the area.
func (a Area) load() string {
	return fmt.Sprintf("import(%q).then((m) => m.%s)", a.From, a.Export)
}

// Mount is the code in main.ts that shows the screen on its paths, with the
// areas it has: an if statement that an else can follow.
func (s Screen) Mount(areas ...Area) string {
	lines := []string{fmt.Sprintf("if (/%s/.test(window.location.pathname)) {", s.Path)}
	if s.Comment != "" {
		lines = append(lines, "  // "+s.Comment)
	}
	if s.Areas {
		lines = append(lines, fmt.Sprintf("  const [{ %s }, ...areas] = await Promise.all([", s.Component), fmt.Sprintf("    import(%q),", s.From))
		for _, a := range areas {
			lines = append(lines, "    "+a.load()+",")
		}
		lines = append(lines, "  ]);", fmt.Sprintf("  mount(%s, { target, props: { areas } });", s.Component))
	} else {
		lines = append(lines, fmt.Sprintf("  const { %s } = await import(%q);", s.Component, s.From), fmt.Sprintf("  mount(%s, { target });", s.Component))
	}
	return strings.Join(append(lines, "}"), "\n")
}

// OwnApp follows the screens' code in main.ts: everywhere else is the
// service's own app. It is imported only there, or its router would answer
// for the screens' pages too.
const OwnApp = ` else {
  const { default: App } = await import("./App.svelte");
  mount(App, { target });
}`
