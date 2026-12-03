package main

import (
	"io"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

// prompt asks for whatever the flags left open. Every question has a flag,
// so scripts and tests never need the form.
func prompt(c *catalog.Catalog, dir *string, o *scaffold.Options, withSet bool, stdin io.Reader, stdout io.Writer, accessible bool) error {
	var fields []huh.Field
	if *dir == "" {
		fields = append(fields, huh.NewInput().Title("Directory").Placeholder("shop").Value(dir).
			Validate(func(s string) error {
				return (scaffold.Options{Name: filepath.Base(s), Module: "example.com/x"}).Validate()
			}))
	}
	if o.Module == "" {
		fields = append(fields, huh.NewInput().Title("Go module path").Placeholder("github.com/acme/shop").Value(&o.Module).
			Validate(func(s string) error { return (scaffold.Options{Name: "x", Module: s}).Validate() }))
	}
	if !withSet {
		opts := make([]huh.Option[string], len(c.Modules))
		for i, m := range c.Modules {
			opts[i] = huh.NewOption(m.Title+" — "+m.Description, m.ID)
		}
		fields = append(fields, huh.NewMultiSelect[string]().Title("Modules").Options(opts...).Value(&o.Modules).
			Validate(func(ids []string) error { _, err := c.Resolve(ids); return err }))
	}
	if len(fields) == 0 {
		return nil
	}
	err := huh.NewForm(huh.NewGroup(fields...)).WithInput(stdin).WithOutput(stdout).WithAccessible(accessible).Run()
	*dir = strings.TrimSpace(*dir)
	return err
}
