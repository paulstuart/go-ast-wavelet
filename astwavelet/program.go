package astwavelet

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// FuncID uniquely identifies a declared function or method: the
// (*types.Func).FullName of its generic origin, such as
// "example.com/m/pkg.F" or "(*example.com/m/pkg.T).M". Package init
// functions, which share a name, are "pkgpath.init#N" in declaration order,
// and a package's variable initializers are the synthetic "pkgpath.init#vars".
type FuncID string

// Program is a type-checked set of packages with every function and method
// declaration indexed by its FuncID.
type Program struct {
	Fset   *token.FileSet
	Module string              // module path, "" outside a module
	Pkgs   []*packages.Package // in-scope packages, sorted by import path
	Files  []*ast.File         // their syntax, in Pkgs order
	Decls  map[FuncID]*ast.FuncDecl

	ids     []FuncID // every key of Decls, sorted
	owner   map[FuncID]*packages.Package
	objs    map[FuncID]*types.Func // nil for init functions
	names   map[FuncID]string      // display names
	entry   map[string]bool        // import paths matched by the load patterns
	inScope map[string]bool        // import paths of Pkgs
	graph   *Graph
}

// LoadProgram loads the packages matching patterns (default ".") relative to
// dir, plus every package of the same module that they import, transitively.
// Packages outside the module are type-checked from export data and are not
// indexed. Any load or type error fails the call: a call graph built over
// broken packages would report false dead code.
func LoadProgram(dir string, patterns ...string) (*Program, error) {
	return loadProgram(dir, patterns, true)
}

func loadProgram(dir string, patterns []string, expand bool) (*Program, error) {
	if len(patterns) == 0 {
		patterns = []string{"."}
	}

	// Pass 1 (cheap: no syntax, no types) finds the in-scope packages.
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:  dir,
	}
	roots, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", dir, err)
	}
	if n := packages.PrintErrors(roots); n > 0 {
		return nil, fmt.Errorf("%d package error(s)", n)
	}
	var module string
	for _, r := range roots {
		if r.Module != nil {
			module = r.Module.Path
			break
		}
	}
	entry := make(map[string]bool)
	scope := make(map[string]bool)
	var walk func(*packages.Package)
	walk = func(p *packages.Package) {
		if scope[p.PkgPath] {
			return
		}
		if !entry[p.PkgPath] && (module == "" || p.Module == nil || p.Module.Path != module) {
			return
		}
		scope[p.PkgPath] = true
		if !expand {
			return
		}
		for _, imp := range p.Imports {
			walk(imp)
		}
	}
	for _, r := range roots {
		entry[r.PkgPath] = true
	}
	for _, r := range roots {
		walk(r)
	}

	// Pass 2 type-checks the in-scope packages from source; everything they
	// import from outside the module comes from export data.
	load2 := patterns
	if module != "" {
		load2 = make([]string, 0, len(scope))
		for path := range scope {
			load2 = append(load2, path)
		}
		slices.Sort(load2)
	}
	fset := token.NewFileSet()
	cfg2 := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports |
			packages.NeedModule,
		Dir:  dir,
		Fset: fset,
	}
	pkgs, err := packages.Load(cfg2, load2...)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", dir, err)
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		return nil, fmt.Errorf("%d package error(s)", n)
	}
	slices.SortFunc(pkgs, func(a, b *packages.Package) int { return strings.Compare(a.PkgPath, b.PkgPath) })

	p := &Program{
		Fset:    fset,
		Module:  module,
		Pkgs:    pkgs,
		Decls:   make(map[FuncID]*ast.FuncDecl),
		owner:   make(map[FuncID]*packages.Package),
		objs:    make(map[FuncID]*types.Func),
		names:   make(map[FuncID]string),
		entry:   entry,
		inScope: make(map[string]bool),
	}
	for _, pkg := range pkgs {
		p.inScope[pkg.PkgPath] = true
		inits := 0
		for _, f := range pkg.Syntax {
			p.Files = append(p.Files, f)
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Name.Name == "_" {
					continue
				}
				var id FuncID
				var obj *types.Func
				if fd.Recv == nil && fd.Name.Name == "init" {
					id = FuncID(fmt.Sprintf("%s.init#%d", pkg.PkgPath, inits))
					inits++
				} else {
					obj, _ = pkg.TypesInfo.Defs[fd.Name].(*types.Func)
					if obj == nil {
						continue
					}
					id = FuncID(obj.FullName())
				}
				p.Decls[id] = fd
				p.owner[id] = pkg
				p.objs[id] = obj
				p.names[id] = displayName(pkg.Name, obj, fd)
				p.ids = append(p.ids, id)
			}
		}
	}
	slices.Sort(p.ids)
	return p, nil
}

// displayName renders a declaration as "pkg.Func" or "pkg.Type.Method", with
// no pointer or type parameters on the receiver.
func displayName(pkgName string, obj *types.Func, fd *ast.FuncDecl) string {
	if obj != nil {
		if n := recvNamed(obj); n != nil {
			return pkgName + "." + n.Obj().Name() + "." + obj.Name()
		}
	}
	return pkgName + "." + fd.Name.Name
}

// recvNamed returns the named receiver type of a method (pointer stripped),
// or nil for a plain function.
func recvNamed(fn *types.Func) *types.Named {
	recv := fn.Signature().Recv()
	if recv == nil {
		return nil
	}
	t := recv.Type()
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	n, _ := types.Unalias(t).(*types.Named)
	return n
}

// Name returns the display name of id ("pkg.Func", "pkg.Type.Method").
func (p *Program) Name(id FuncID) string {
	if n, ok := p.names[id]; ok {
		return n
	}
	return string(id)
}

// IDs returns every declared function's FuncID, sorted.
func (p *Program) IDs() []FuncID { return p.ids }

// isInit reports whether id is a package init function or variable-initializer node.
func isInit(id FuncID) bool {
	i := strings.LastIndex(string(id), ".init#")
	return i >= 0
}

// EntryFuncs resolves an entry-point name to FuncIDs. It accepts an exact
// FuncID, a display name ("pkg.Func", "pkg.Type.Method"), or a short name
// ("main", "Handler", "Server.Run"). Packages matched by the load patterns are
// searched first; only if nothing matches there are the other in-scope
// packages searched.
func (p *Program) EntryFuncs(entry string) []FuncID {
	if _, ok := p.Decls[FuncID(entry)]; ok {
		return []FuncID{FuncID(entry)}
	}
	match := func(onlyEntry bool) []FuncID {
		var out []FuncID
		for _, id := range p.ids {
			if isInit(id) || (onlyEntry && !p.entry[p.owner[id].PkgPath]) {
				continue
			}
			name := p.names[id]
			short := name[strings.Index(name, ".")+1:]
			if name == entry || short == entry {
				out = append(out, id)
			}
		}
		return out
	}
	if ids := match(true); len(ids) > 0 {
		return ids
	}
	return match(false)
}
