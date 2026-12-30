package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"

	"golang.org/x/tools/go/packages"
)

const needed = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedDeps | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo

func main() {
	root := flag.String("root", "..", "folder of the server")
	flag.Parse()
	loaded, err := packages.Load(&packages.Config{Mode: needed, Dir: *root}, "./...")
	if err != nil || packages.PrintErrors(loaded) > 0 {
		fmt.Fprintln(os.Stderr, "the server could not be loaded", err)
		os.Exit(2)
	}
	found := 0
	for _, known := range loaded {
		for _, file := range known.Syntax {
			for _, place := range outside(known.TypesInfo, file) {
				fmt.Println(known.Fset.Position(place), "a transaction uses the context from outside it")
				found++
			}
		}
	}
	if found > 0 {
		os.Exit(1)
	}
}

func outside(info *types.Info, file *ast.File) (found []token.Pos) {
	ast.Inspect(file, func(node ast.Node) bool {
		work, ok := node.(*ast.FuncLit)
		if !ok || !transactional(info, work) {
			return true
		}
		ast.Inspect(work.Body, func(node ast.Node) bool {
			expression, ok := node.(ast.Expr)
			if !ok || !info.Types[expression].IsValue() || !isContext(info.TypeOf(expression)) {
				return true
			}
			switch written := expression.(type) {
			case *ast.Ident:
				known := info.Uses[written]
				if known != nil && (known.Pos() < work.Pos() || known.Pos() > work.End()) {
					found = append(found, written.Pos())
				}
			case *ast.SelectorExpr:
				found = append(found, written.Pos())
			case *ast.CallExpr:
				if called, ok := written.Fun.(*ast.SelectorExpr); ok && len(written.Args) == 0 && called.Sel.Name == "Context" {
					found = append(found, written.Pos())
				}
			}
			return true
		})
		return false
	})
	return found
}

func transactional(info *types.Info, work *ast.FuncLit) bool {
	given := info.TypeOf(work).(*types.Signature).Params()
	return given.Len() > 1 && isContext(given.At(0).Type()) && given.At(1).Type().String() == "*aphel/database.Tx"
}

func isContext(known types.Type) bool { return known != nil && known.String() == "context.Context" }
