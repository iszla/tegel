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
