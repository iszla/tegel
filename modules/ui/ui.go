// Package ui has the Svelte components that tegel's services share, and
// their look (ADR-0032). Services get the components' source from
// `tegel sync`; this package serves the look to pages without Svelte. A
// service with only a frontend imports it for its side effect of being a
// dependency:
//
//	import _ "github.com/iszla/tegel/modules/ui"
package ui

import _ "embed"

// CSS is tegel.css: the look of every component, and the defaults of the
// variables in a service's theme.css, which is to come after it. Its classes
// work on plain HTML, such as pages rendered with modules/ssr.
//
//go:embed browser/ui/tegel.css
var CSS string
