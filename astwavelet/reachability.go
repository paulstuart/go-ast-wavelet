package astwavelet

import (
	"go/ast"
	"go/token"
	"strings"
)

// DeadCodeReport classifies every function in the package into one of three
// reachability categories.
type DeadCodeReport struct {
	// Called functions are reachable via call edges from the entry point.
	Called []FuncRef

	// Referenced functions are reachable only indirectly: used as a value
	// (callback, FuncMap entry), run by init or a package-level variable
	// initializer, or called by another Referenced function. They may run,
	// so do not delete them without checking the reference sites.
	Referenced []FuncRef

	// Unreachable functions are in neither set. They are candidates only:
	// use from tests, other modules, reflection, or templates calling methods
	// is not visible here.
	Unreachable []FuncRef
}

// FuncRef identifies one function declaration.
type FuncRef struct {
	Name string
	File string
	Line int
}

// computeDeadCode sorts every function in index into the report's categories.
//
// called holds the functions reachable via call edges from the entry point.
// Everything else reachable is Referenced: functions named in called bodies,
// init functions, and package-level variable initializers, plus whatever those
// functions reach in turn.
func computeDeadCode(files []*ast.File, index FuncIndex, fset *token.FileSet, called map[string]bool) DeadCodeReport {
	referenced := make(map[string]bool)
	var pending []ast.Node // reachable code not yet scanned

	mark := func(fd *ast.FuncDecl) {
		key := funcDeclKey(fd, index)
		if key == "" || called[key] || referenced[key] {
			return
		}
		referenced[key] = true
		if fd.Body != nil {
			pending = append(pending, fd.Body)
		}
	}

	for name := range called {
		if fd := index[name]; fd != nil && fd.Body != nil {
			pending = append(pending, fd.Body)
		}
	}
	// The runtime runs these without any visible call.
	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok == token.VAR {
					pending = append(pending, d)
				}
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" && d.Body != nil {
					mark(d)
					// A package may have several init functions but the
					// index keeps one, so scan each body regardless.
					pending = append(pending, d.Body)
				}
			}
		}
	}

	for len(pending) > 0 {
		node := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, fd := range namedFuncs(node, index) {
			mark(fd)
		}
	}

	var report DeadCodeReport
	for key, fd := range index {
		if funcDeclKey(fd, index) != key {
			continue // alias of a function listed under its qualified name
		}
		pos := fset.Position(fd.Pos())
		ref := FuncRef{Name: key, File: pos.Filename, Line: pos.Line}
		switch {
		case called[key]:
			report.Called = append(report.Called, ref)
		case referenced[key]:
			report.Referenced = append(report.Referenced, ref)
		default:
			report.Unreachable = append(report.Unreachable, ref)
		}
	}

	sortFuncRefs(report.Called)
	sortFuncRefs(report.Referenced)
	sortFuncRefs(report.Unreachable)

	return report
}

// namedFuncs returns the functions in index that node mentions, whether called
// or used as values. Matching is by name only, so it can include functions
// that merely share a name with a variable or field.
func namedFuncs(node ast.Node, index FuncIndex) []*ast.FuncDecl {
	var found []*ast.FuncDecl
	ast.Inspect(node, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			found = append(found, index.resolve(v)...)
			// Visit only X: Sel is not a plain local name.
			found = append(found, namedFuncs(v.X, index)...)
			return false
		case *ast.Ident:
			found = append(found, index.resolve(v)...)
		}
		return true
	})
	return found
}

// collectCalledNames walks a call graph tree and returns the set of all
// function names that appear in it (i.e., are reachable via call edges).
func collectCalledNames(root *WaveletNode) map[string]bool {
	called := make(map[string]bool)
	var walk func(*WaveletNode)
	walk = func(wn *WaveletNode) {
		if wn == nil {
			return
		}
		// Strip the recursion marker from stub nodes.
		name := strings.TrimSuffix(wn.Name, " (↺)")
		if name != "" {
			called[name] = true
		}
		for _, child := range wn.Children {
			walk(child)
		}
	}
	walk(root)
	return called
}

func sortFuncRefs(refs []FuncRef) {
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && refs[j].Name < refs[j-1].Name; j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
		}
	}
}
