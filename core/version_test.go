package core

import "testing"

func TestVersionFrom(t *testing.T) {
	for _, c := range []struct{ stamped, module, want string }{
		{"v1.2.3", "v1.2.4-0.20261226-abc+dirty", "v1.2.3"},
		{"", "v1.2.4-0.20261226-abc+dirty", "v1.2.4-0.20261226-abc+dirty"},
		{"", "(devel)", "dev"},
		{"", "", "dev"},
	} {
		if got := versionFrom(c.stamped, c.module); got != c.want {
			t.Errorf("versionFrom(%q, %q) = %q, want %q", c.stamped, c.module, got, c.want)
		}
	}
}
