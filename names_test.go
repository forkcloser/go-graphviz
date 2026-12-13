package graphviz_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// exportsOf is the exported top-level names of the package in dir, test
// files apart: its types, constants and variables in values, its functions
// in funcs.
func exportsOf(t *testing.T, dir string) (values, funcs map[string]bool) {
	t.Helper()

	values, funcs = map[string]bool{}, map[string]bool{}

	for _, file := range sourceOf(t, dir) {
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil && decl.Name.IsExported() {
					funcs[decl.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					for _, name := range specNames(spec) {
						if name.IsExported() {
							values[name.Name] = true
						}
					}
				}
			}
		}
	}

	return values, funcs
}

// specNames is the names a type, constant or variable declaration gives.
func specNames(spec ast.Spec) []*ast.Ident {
	switch spec := spec.(type) {
	case *ast.TypeSpec:
		return []*ast.Ident{spec.Name}
	case *ast.ValueSpec:
		return spec.Names
	default:
		return nil
	}
}

// sourceOf is the files of the package in dir, test files apart.
func sourceOf(t *testing.T, dir string) []*ast.File {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	var files []*ast.File

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}

		files = append(files, file)
	}

	if len(files) == 0 {
		t.Fatalf("no Go file in %s", dir)
	}

	return files
}

// aliasesOf is what this package's declarations give a name of their own
// to, of the package pkg: for every `type T = pkg.X` and `N = pkg.X`, the
// name here by the name there.
func aliasesOf(t *testing.T, pkg string) map[string]string {
	t.Helper()

	names := map[string]string{}

	note := func(here *ast.Ident, expr ast.Expr) {
		sel, ok := expr.(*ast.SelectorExpr)
		if !ok {
			return
		}

		if from, ok := sel.X.(*ast.Ident); ok && from.Name == pkg {
			names[sel.Sel.Name] = here.Name
		}
	}

	for _, file := range sourceOf(t, ".") {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}

			for _, spec := range gen.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					note(spec.Name, spec.Type)
				case *ast.ValueSpec:
					for i, value := range spec.Values {
						if i < len(spec.Names) {
							note(spec.Names[i], value)
						}
					}
				}
			}
		}
	}

	return names
}

// The package names all of cgraph: a type, a value or an error cgraph gains
// is given its name here, the same name, and a function its function, or a
// program that builds a graph has two packages to import again.
func TestThePackageNamesAllOfCgraph(t *testing.T) {
	values, funcs := exportsOf(t, "cgraph")
	have := aliasesOf(t, "cgraph")
	_, ours := exportsOf(t, ".")

	// Open is Graphviz.Graph, which takes the name and the kind as options.
	delete(funcs, "Open")

	// The one name that is not cgraph's: a Desc says little outside cgraph.
	renamed := map[string]string{"Desc": "GraphDescriptor"}

	for _, name := range slices.Sorted(maps.Keys(values)) {
		want := name
		if other, ok := renamed[name]; ok {
			want = other
		}

		switch here, ok := have[name]; {
		case !ok:
			t.Errorf("cgraph.%s has no name in this package", name)
		case here != want:
			t.Errorf("cgraph.%s is %s in this package, want %s", name, here, want)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(funcs)) {
		if !ours[name] {
			t.Errorf("cgraph.%s has no function in this package", name)
		}
	}
}

// Of gvc the package names the errors its functions return and what a font
// loader is written with, and nothing else: gvc's contexts and plugins are
// reached there. An error gvc gains is named here or said here not to come
// out of this package, and a name added here for anything else of gvc fails.
func TestThePackageNamesOfGvcItsErrorsAndTheFontLoader(t *testing.T) {
	values, _ := exportsOf(t, "gvc")

	want := map[string]bool{
		"FontLoader":      true,
		"TextFont":        true,
		"PostScriptAlias": true,
	}

	for name := range values {
		if strings.HasPrefix(name, "Err") {
			want[name] = true
		}
	}

	// A render of this package lays its graph out and renders it in one turn
	// in the module: it is the one laid out last.
	delete(want, "ErrNotLaidOutLast")
	// The same error as cgraph.ErrInProgress, which has the name.
	if !errors.Is(gvc.ErrInProgress, cgraph.ErrInProgress) {
		t.Error("gvc.ErrInProgress is not cgraph.ErrInProgress, and has no name in this package")
	}

	delete(want, "ErrInProgress")

	have := aliasesOf(t, "gvc")

	for _, name := range slices.Sorted(maps.Keys(want)) {
		switch here, ok := have[name]; {
		case !ok:
			t.Errorf("gvc.%s has no name in this package", name)
		case here != name:
			t.Errorf("gvc.%s is %s in this package, want %s", name, here, name)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(have)) {
		if !want[name] {
			t.Errorf("gvc.%s has a name in this package, which names gvc's errors and its font loader alone", name)
		}
	}
}

// Canon and CanonStr are cgraph's: the same string, for a word, a string to
// quote, one with a quote in it, the empty one, and between angle brackets.
func TestCanonIsCgraphs(t *testing.T) {
	for _, s := range []string{"a", "a b", `a"b`, ""} {
		got, err := graphviz.CanonStr(s)
		want, wantErr := cgraph.CanonStr(s)

		if got != want || !errors.Is(err, wantErr) {
			t.Errorf("CanonStr(%q) = %q, %v; cgraph's is %q, %v", s, got, err, want, wantErr)
		}

		for _, html := range []int{0, 1} {
			got, err := graphviz.Canon(s, html)
			want, wantErr := cgraph.Canon(s, html)

			if got != want || !errors.Is(err, wantErr) {
				t.Errorf("Canon(%q, %d) = %q, %v; cgraph's is %q, %v", s, html, got, err, want, wantErr)
			}
		}
	}

	if got, err := graphviz.CanonStr("a b"); got != `"a b"` || err != nil {
		t.Errorf(`CanonStr("a b") = %q, %v, want "a b" in quotes`, got, err)
	}

	if got, err := graphviz.Canon("a b", 1); got != "<a b>" || err != nil {
		t.Errorf(`Canon("a b", 1) = %q, %v, want <a b>`, got, err)
	}
}
