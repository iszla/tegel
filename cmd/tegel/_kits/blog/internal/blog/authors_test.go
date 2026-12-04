package blog

import (
	"testing"

	"github.com/iszla/tegel/modules/auth"
)

func TestRoleFromPrincipal(t *testing.T) {
	for roles, want := range map[string]Role{
		"admin":       Editor,
		"blog-editor": Editor,
		"blog-writer": Writer,
		"viewer":      NoRole,
		"":            NoRole,
	} {
		p := &auth.Principal{Subject: "usr_1", Roles: []string{roles}}
		if got := roleOf(p); got != want {
			t.Errorf("%q: got %v want %v", roles, got, want)
		}
	}
	if roleOf(nil) != NoRole {
		t.Fatal("anonymous")
	}
}
