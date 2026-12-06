package catalog

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestLoadErrors(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"bad yaml":    {"modules/x/module.yaml": {Data: []byte("id: [")}},
		"id mismatch": {"modules/x/module.yaml": {Data: []byte("id: y")}},
		"shared path without detect": {
			"modules/x/module.yaml": {Data: []byte("id: x\npath: modules/x")},
			"modules/y/module.yaml": {Data: []byte("id: y\npath: modules/x")},
		},
	} {
		if _, err := load(fsys); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestResolveGroupWithoutDefaultAndUnknownRequirement(t *testing.T) {
	c, err := load(fstest.MapFS{
		"modules/a/module.yaml": {Data: []byte("id: a\nrequires: ['group:queue']")},
		"modules/b/module.yaml": {Data: []byte("id: b\nrequires: [nope]")},
		"modules/q/module.yaml": {Data: []byte("id: q\ngroup: queue")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resolve([]string{"a"}); err == nil || !strings.Contains(err.Error(), "queue") {
		t.Errorf("a: %v", err)
	}
	if got, err := c.Resolve([]string{"a", "q"}); err != nil || len(got) != 2 {
		t.Errorf("a+q: %v %v", got, err)
	}
	if _, err := c.Resolve([]string{"b"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("b: %v", err)
	}
}

// Modules sharing a tegel module path are told apart in a service by
// their detect text; one of them may go without.
func TestLoadAcceptsSharedPathWithDetect(t *testing.T) {
	if _, err := load(fstest.MapFS{
		"modules/x/module.yaml": {Data: []byte("id: x\npath: modules/x")},
		"modules/y/module.yaml": {Data: []byte("id: y\npath: modules/x\ndetect: x.NewY(")},
	}); err != nil {
		t.Fatal(err)
	}
}
