package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	longestFunction = 80
	longestFile     = 500
	shortestCopy    = 120
)

var sqlText = regexp.MustCompile("^[\"`]\\s*(SELECT|INSERT|UPDATE|DELETE|REPLACE)\\s")

type source struct {
	path   string
	file   *ast.File
	text   []byte
	places *token.FileSet
}

func (s *source) line(at token.Pos) int { return s.places.Position(at).Line }

func (s *source) generated() bool { return ast.IsGenerated(s.file) }

func (s *source) module() string {
	parts := strings.Split(s.path, "/")
	if len(parts) < 3 || parts[0] != "modules" {
		return ""
	}
	return parts[1]
}

func load(root string) ([]*source, error) {
	var found []*source
	places := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		name = filepath.ToSlash(name)
		if entry.IsDir() {
			if name == "tools" || name == "third_party" || entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(places, name, text, parser.ParseComments)
		if err != nil {
			return err
		}
		if one := (&source{name, file, text, places}); !one.generated() {
			found = append(found, one)
		}
		return nil
	})
	return found, err
}

func sizes(one *source) []string {
	var problems []string
	if lines := one.line(one.file.End()); lines > longestFile {
		problems = append(problems, fmt.Sprintf("%s: %d lines, the limit is %d", one.path, lines, longestFile))
	}
	for _, declared := range one.file.Decls {
		function, ok := declared.(*ast.FuncDecl)
		if !ok {
			continue
		}
		start := one.line(function.Pos())
		if lines := one.line(function.End()) - start + 1; lines > longestFunction {
			problems = append(problems, fmt.Sprintf("%s:%d: %s has %d lines, the limit is %d", one.path, start, function.Name.Name, lines, longestFunction))
		}
	}
	return problems
}

func imports(one *source) []string {
	owner := one.module()
	contract := strings.HasPrefix(one.path, "contracts/")
	if owner == "" && !contract {
		return nil
	}
	var problems []string
	for _, imported := range one.file.Imports {
		path, _ := strconv.Unquote(imported.Path.Value)
		other, isModule := strings.CutPrefix(path, "aphel/modules/")
		if isModule && strings.Split(other, "/")[0] != owner {
			problems = append(problems, fmt.Sprintf("%s:%d: imports the module %s", one.path, one.line(imported.Pos()), other))
		}
	}
	return problems
}

func handles(one *source) bool {
	return slices.ContainsFunc(one.file.Decls, func(declared ast.Decl) bool {
		function, ok := declared.(*ast.FuncDecl)
		if !ok {
			return false
		}
		return slices.ContainsFunc(function.Type.Params.List, func(field *ast.Field) bool {
			kind, ok := field.Type.(*ast.SelectorExpr)
			return ok && kind.Sel.Name == "ResponseWriter"
		})
	})
}

func statements(one *source) []string {
	inStore := strings.HasPrefix(filepath.Base(one.path), "store") || strings.Contains(one.path, "/store/")
	if inStore || one.module() == "" && !handles(one) {
		return nil
	}
	var problems []string
	ast.Inspect(one.file, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if ok && literal.Kind == token.STRING && sqlText.MatchString(literal.Value) {
			problems = append(problems, fmt.Sprintf("%s:%d: SQL outside a store", one.path, one.line(literal.Pos())))
		}
		return true
	})
	return problems
}

func main() {
	root := flag.String("root", "..", "folder of the server")
	flag.Parse()
	sources, err := load(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	var problems []string
	for _, one := range sources {
		problems = slices.Concat(problems, sizes(one), imports(one), statements(one))
	}
	problems = append(problems, copies(sources, shortestCopy)...)
	for _, problem := range problems {
		fmt.Println(problem)
	}
	if len(problems) > 0 {
		fmt.Printf("%d problems\n", len(problems))
		os.Exit(1)
	}
}
