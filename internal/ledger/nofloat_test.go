package ledger_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// TestPackageHasNoFloatingPoint proves money never goes through binary
// floating point in the domain: no float types and no float literals in any
// Go file of this package, tests included.
func TestPackageHasNoFloatingPoint(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list package files: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found in the package directory")
	}

	fset := token.NewFileSet()
	for _, name := range files {
		src, err := os.ReadFile(name) // #nosec G304 -- name comes from a glob of this package directory
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.Ident:
				if node.Name == "float32" || node.Name == "float64" {
					t.Errorf("%s: %s is not allowed in the ledger domain", fset.Position(node.Pos()), node.Name)
				}
			case *ast.BasicLit:
				if node.Kind == token.FLOAT {
					t.Errorf("%s: float literal %s is not allowed in the ledger domain", fset.Position(node.Pos()), node.Value)
				}
			}
			return true
		})
	}
}
