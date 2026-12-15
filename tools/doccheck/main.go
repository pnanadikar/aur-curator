// Command doccheck reports exported identifiers without a doc comment,
// and packages without a package comment (AGENTS.md § Code Quality, #537,
// #577).
//
// Usage: go run ./tools/doccheck [dir]   (default ".")
//
// Checked, in non-test .go files:
//
//   - exported types and functions;
//   - methods with an exported name on an exported type (a method on an
//     unexported type is not in the package's documentation);
//   - exported constants and variables. One in a parenthesized block is
//     documented by the block's comment, by its own comment above it, or
//     by a comment at the end of its line, as go doc shows each of them;
//   - packages: each directory's non-test files need a package comment
//     in one of them, as go doc shows it ("Package x …", or "Command x …"
//     for a command).
//
// Not checked: struct fields, interface methods, and whether a comment
// starts with the identifier's name. _test.go files,
// vendor/, testdata/ and hidden directories are not scanned.
//
// Prints each finding as file:line: kind name (dir: package name for a
// package), then a summary. Exits 1 if any identifier or package lacks a
// doc comment, 2 on a scan error.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	checked, missing, err := scan(root, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("%d exported identifiers and packages checked, %d without a doc comment\n", checked, missing)
	if missing > 0 {
		os.Exit(1)
	}
}

// pkgDoc is what scan learns about one directory's package: its name and
// whether any non-test file carries a package comment.
type pkgDoc struct {
	name       string
	documented bool
}

// scan walks root, reports each exported identifier without a doc
// comment, then each package without a package comment, to w, and
// returns how many were checked and how many lacked one.
func scan(root string, w io.Writer) (checked, missing int, err error) {
	fset := token.NewFileSet()
	pkgs := map[string]*pkgDoc{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		dir := filepath.Dir(path)
		p := pkgs[dir]
		if p == nil {
			p = &pkgDoc{name: f.Name.Name}
			pkgs[dir] = p
		}
		p.documented = p.documented || f.Doc != nil
		c, m, err := scanFile(fset, f, w)
		checked += c
		missing += m
		return err
	})
	if err != nil {
		return checked, missing, err
	}
	dirs := make([]string, 0, len(pkgs))
	for dir := range pkgs {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		checked++
		if pkgs[dir].documented {
			continue
		}
		missing++
		if _, err := fmt.Fprintf(w, "%s: package %s\n", dir, pkgs[dir].name); err != nil {
			return checked, missing, err
		}
	}
	return checked, missing, nil
}

// skipDir reports whether a directory is left out of the scan. testdata/
// is skipped so the fixture's undocumented identifiers don't fail the
// real-repo run.
func skipDir(name string) bool {
	return name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".")
}

// scanFile checks f's top-level declarations and reports each exported
// identifier without a doc comment to w. A failed write is returned: a
// report that silently dropped findings would be worse than none.
func scanFile(fset *token.FileSet, f *ast.File, w io.Writer) (checked, missing int, err error) {
	report := func(pos token.Pos, kind, name string, documented bool) {
		checked++
		if documented || err != nil {
			return
		}
		missing++
		_, err = fmt.Fprintf(w, "%s: %s %s\n", fset.Position(pos), kind, name)
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if !d.Name.IsExported() {
				continue
			}
			if d.Recv == nil {
				report(d.Pos(), "func", d.Name.Name, d.Doc != nil)
				continue
			}
			recv := receiverType(d.Recv)
			if recv == "" || !ast.IsExported(recv) {
				continue
			}
			report(d.Pos(), "method", recv+"."+d.Name.Name, d.Doc != nil)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() {
						report(s.Pos(), "type", s.Name.Name, s.Doc != nil || d.Doc != nil)
					}
				case *ast.ValueSpec:
					for _, id := range s.Names {
						if id.IsExported() {
							report(id.Pos(), d.Tok.String(), id.Name, s.Doc != nil || d.Doc != nil || s.Comment != nil)
						}
					}
				}
			}
		}
	}
	return checked, missing, err
}

// receiverType returns the name of a method's receiver type, without a
// pointer or type parameters, or "" if it has none.
func receiverType(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	t := recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	switch g := t.(type) {
	case *ast.IndexExpr:
		t = g.X
	case *ast.IndexListExpr:
		t = g.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
