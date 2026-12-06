package authz_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestPlaceholdersAreInOrder guards q: on SQLite it turns every $N into a
// positional ?, so a query whose placeholders aren't $1, $2, … in order
// binds its arguments to the wrong columns.
func TestPlaceholdersAreInOrder(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	placeholder := regexp.MustCompile(`\$(\d+)`)
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			prev := 0
			for _, m := range placeholder.FindAllStringSubmatch(lit.Value, -1) {
				n, _ := strconv.Atoi(m[1])
				if n <= prev {
					t.Errorf("%s: $%d after $%d", fset.Position(lit.Pos()), n, prev)
				}
				prev = n
			}
			return true
		})
	}
}
