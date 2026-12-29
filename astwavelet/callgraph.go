package astwavelet

import (
	"go/ast"
	"go/token"
)

// FuncIndex is the loaded, type-checked program that BuildCallGraph walks.
//
// Deprecated: FuncIndex used to be a map from names to declarations; names
// collided across packages and one declaration had several keys, which broke
// reachability. Use *Program, whose Decls map is keyed by FuncID.
type FuncIndex = *Program

// LoadPackage loads the Go package at dir and all same-module packages it
// transitively imports, returning a unified file set, the AST files, and the
// type-checked program.
//
// Deprecated: use LoadProgram.
func LoadPackage(dir string) (*token.FileSet, []*ast.File, FuncIndex, error) {
	p, err := LoadProgram(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	return p.Fset, p.Files, p, nil
}

// LoadDir loads only the package in dir, without the same-module packages it
// imports. Calls into those packages are not followed.
func LoadDir(dir string) (*token.FileSet, []*ast.File, FuncIndex, error) {
	p, err := loadProgram(dir, nil, false)
	if err != nil {
		return nil, nil, nil, err
	}
	return p.Fset, p.Files, p, nil
}

// BuildCallGraph returns the call tree rooted at entryName (see Graph.Tree),
// or nil if no function matches it. fset is unused; it is kept for source
// compatibility.
//
// Deprecated: use index.Graph().Tree(entryName).
func BuildCallGraph(entryName string, index FuncIndex, fset *token.FileSet) *WaveletNode {
	if index == nil {
		return nil
	}
	return index.Graph().Tree(entryName)
}

func receiverType(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.StarExpr:
		return receiverType(v.X)
	case *ast.Ident:
		return v.Name
	case *ast.IndexExpr:
		return receiverType(v.X)
	case *ast.IndexListExpr:
		return receiverType(v.X)
	}
	return ""
}

// bodyComplexity sums BaselineComplexity across all AST nodes in a function's
// body, giving each call graph node a realistic initial score.
func bodyComplexity(fd *ast.FuncDecl) float64 {
	total := BaselineComplexity(fd)
	if fd.Body == nil {
		return total
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if n != nil {
			total += BaselineComplexity(n)
		}
		return true
	})
	return total
}
