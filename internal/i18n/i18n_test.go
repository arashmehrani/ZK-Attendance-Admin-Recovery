package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// values that are data, not interface text: device defaults, unit names and
// protocol words stay identical in both languages.
var untranslated = map[string]bool{
	"0": true, "10": true, "4370": true, "115200": true, "COM1": true,
	"USB": true, "TCP/IP": true, "UID": true,
}

var digitsOnly = regexp.MustCompile(`^[0-9]+$`)

// TestEveryUIStringIsTranslated reads the ui package and fails when a string
// passed to T or Tf has no Persian entry. It is the guard against a label that
// silently stays English after someone edits the UI.
func TestEveryUIStringIsTranslated(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "ui", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("cannot list ui sources: %v", err)
	}
	seen := map[string]string{}
	fset := token.NewFileSet()
	for _, path := range files {
		if filepath.Ext(path) != ".go" || filepath.Base(path) == "language.go" {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || (fn.Name != "T" && fn.Name != "Tf") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil || key == "" {
				return true
			}
			seen[key] = path
			return true
		})
	}
	for key, path := range seen {
		if untranslated[key] || digitsOnly.MatchString(key) {
			continue
		}
		if _, ok := persian[key]; !ok {
			t.Errorf("%s: T(%q) has no Persian entry", path, key)
		}
	}
}
