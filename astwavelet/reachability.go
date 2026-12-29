package astwavelet

import (
	"go/types"
	"strings"
)

// DeadCodeReport partitions every declared function and method in scope
// (package init functions excepted) into exactly one bucket.
type DeadCodeReport struct {
	// Called: reachable from the entry point or a package initializer through
	// call edges alone (direct calls and interface dispatch).
	Called []FuncRef

	// Referenced: reachable only through a use as a value somewhere on the way
	// (a callback, http.HandleFunc target, FuncMap entry, method value). Alive
	// at runtime if that value is ever invoked; verify before removing.
	Referenced []FuncRef

	// InterfaceSatisfying: unreached methods that implement an interface
	// declared outside the analyzed packages (fmt.Stringer, error,
	// json.Marshaler, sort.Interface, ...). Code without an AST here (the
	// standard library, dependencies) may call them; Via names the interface.
	InterfaceSatisfying []FuncRef

	// Unreachable: everything else. Deletion candidates.
	Unreachable []FuncRef
}

// FuncRef locates a function in the report.
type FuncRef struct {
	ID   FuncID
	Name string // "pkg.Func" or "pkg.Type.Method"
	File string
	Line int
	Via  string `json:",omitempty"` // InterfaceSatisfying: the interface satisfied
}

// DeadCode classifies every declaration given the entry functions; package
// initializers are always roots.
func (g *Graph) DeadCode(entries []FuncID) DeadCodeReport {
	p := g.Prog
	roots := append(append([]FuncID{}, entries...), g.Inits...)
	called := g.Reach(roots, isCall)
	any := g.Reach(roots, func(EdgeKind) bool { return true })
	var ext *extInterfaces

	var r DeadCodeReport
	for _, id := range p.ids {
		if isInit(id) {
			continue
		}
		pos := p.Fset.Position(p.Decls[id].Pos())
		ref := FuncRef{ID: id, Name: p.Name(id), File: pos.Filename, Line: pos.Line}
		switch {
		case called[id]:
			r.Called = append(r.Called, ref)
		case any[id]:
			r.Referenced = append(r.Referenced, ref)
		default:
			if ext == nil {
				ext = collectExtInterfaces(p)
			}
			if via := ext.satisfied(p.objs[id]); via != "" {
				ref.Via = via
				r.InterfaceSatisfying = append(r.InterfaceSatisfying, ref)
			} else {
				r.Unreachable = append(r.Unreachable, ref)
			}
		}
	}
	for _, b := range []*[]FuncRef{&r.Called, &r.Referenced, &r.InterfaceSatisfying, &r.Unreachable} {
		sortFuncRefs(*b)
	}
	return r
}

type namedIface struct {
	name  string
	iface *types.Interface
}

// extInterfaces indexes, by method name, the non-generic interfaces declared
// in packages imported (transitively) by the program but outside its scope
// and module, plus the predeclared error.
type extInterfaces struct {
	byMethod map[string][]namedIface
}

func collectExtInterfaces(p *Program) *extInterfaces {
	ext := &extInterfaces{byMethod: make(map[string][]namedIface)}
	addIface := func(name string, iface *types.Interface) {
		for i := range iface.NumMethods() {
			m := iface.Method(i).Name()
			ext.byMethod[m] = append(ext.byMethod[m], namedIface{name, iface})
		}
	}
	addIface("error", types.Universe.Lookup("error").Type().Underlying().(*types.Interface))

	seen := make(map[*types.Package]bool)
	var visit func(*types.Package)
	visit = func(tp *types.Package) {
		if seen[tp] {
			return
		}
		seen[tp] = true
		path := tp.Path()
		inModule := p.inScope[path] || (p.Module != "" && (path == p.Module || strings.HasPrefix(path, p.Module+"/")))
		if !inModule {
			scope := tp.Scope()
			for _, name := range scope.Names() {
				tn, ok := scope.Lookup(name).(*types.TypeName)
				if !ok || tn.IsAlias() {
					continue
				}
				iface, ok := tn.Type().Underlying().(*types.Interface)
				if !ok || iface.NumMethods() == 0 || isGenericNamed(tn.Type()) {
					continue
				}
				addIface(tp.Name()+"."+name, iface)
			}
		}
		for _, imp := range tp.Imports() {
			visit(imp)
		}
	}
	for _, pkg := range p.Pkgs {
		if pkg.Types != nil {
			visit(pkg.Types)
		}
	}
	return ext
}

// satisfied returns the name of an external interface that method fn's
// receiver type implements, with fn among its methods, or "".
func (ext *extInterfaces) satisfied(fn *types.Func) string {
	if fn == nil {
		return ""
	}
	n := recvNamed(fn)
	if n == nil || n.TypeParams().Len() > 0 {
		return ""
	}
	for _, c := range ext.byMethod[fn.Name()] {
		if types.Implements(n, c.iface) || types.Implements(types.NewPointer(n), c.iface) {
			return c.name
		}
	}
	return ""
}

func sortFuncRefs(refs []FuncRef) {
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && less(refs[j], refs[j-1]); j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
		}
	}
}

func less(a, b FuncRef) bool {
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.ID < b.ID
}
