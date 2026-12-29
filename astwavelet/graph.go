package astwavelet

import (
	"go/ast"
	"go/token"
	"go/types"
	"math"
	"math/bits"
	"slices"

	"golang.org/x/tools/go/packages"
)

// EdgeKind says how a function reaches another.
type EdgeKind uint8

const (
	// Static is a direct call to a function or concrete method.
	Static EdgeKind = iota
	// Dynamic is a call through an interface method, resolved to every
	// in-scope method whose receiver type implements the interface.
	Dynamic
	// Ref is a use of a function or method as a value (callback, method
	// value, registration in a map or FuncMap) rather than a call.
	Ref
)

func (k EdgeKind) String() string {
	switch k {
	case Static:
		return "static"
	case Dynamic:
		return "dynamic"
	case Ref:
		return "ref"
	}
	return "?"
}

func isCall(k EdgeKind) bool { return k != Ref }

// Edge is one outgoing reference from a function.
type Edge struct {
	Callee FuncID
	Kind   EdgeKind
	Pos    token.Pos // first occurrence in the caller
}

// Graph is the call graph over a Program's declarations. Out lists each
// function's edges in source order, one per (callee, kind).
type Graph struct {
	Prog *Program
	Out  map[FuncID][]Edge
	// Inits are the package init functions and the synthetic
	// "pkgpath.init#vars" nodes for package-level variable initializers:
	// always reachable, whatever the entry point.
	Inits []FuncID

	methodsByName map[string][]FuncID
	implCache     map[*types.Func][]FuncID
	energy        map[FuncID]float64
}

// Graph returns p's call graph, building it on first use.
func (p *Program) Graph() *Graph {
	if p.graph == nil {
		p.graph = BuildGraph(p)
	}
	return p.graph
}

// BuildGraph resolves every call and function-value reference in p with type
// information.
func BuildGraph(p *Program) *Graph {
	g := &Graph{
		Prog:          p,
		Out:           make(map[FuncID][]Edge),
		methodsByName: make(map[string][]FuncID),
		implCache:     make(map[*types.Func][]FuncID),
	}
	for _, id := range p.ids {
		obj := p.objs[id]
		if obj == nil {
			continue
		}
		if recv := obj.Signature().Recv(); recv != nil && !types.IsInterface(recv.Type()) {
			g.methodsByName[obj.Name()] = append(g.methodsByName[obj.Name()], id)
		}
	}
	for _, id := range p.ids {
		if isInit(id) {
			g.Inits = append(g.Inits, id)
		}
		if fd := p.Decls[id]; fd.Body != nil {
			g.Out[id] = g.extract(p.owner[id], fd.Body)
		}
	}
	for _, pkg := range p.Pkgs {
		var inits []ast.Node
		for _, f := range pkg.Syntax {
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.VAR {
					continue
				}
				for _, spec := range gd.Specs {
					for _, v := range spec.(*ast.ValueSpec).Values {
						inits = append(inits, v)
					}
				}
			}
		}
		if len(inits) > 0 {
			id := FuncID(pkg.PkgPath + ".init#vars")
			g.Out[id] = g.extract(pkg, inits...)
			g.Inits = append(g.Inits, id)
		}
	}
	return g
}

// extract returns the edges out of the given syntax: every identifier that
// denotes an in-scope function or method, classified by whether it is the
// callee of a call.
func (g *Graph) extract(pkg *packages.Package, nodes ...ast.Node) []Edge {
	info := pkg.TypesInfo
	callee := make(map[ast.Expr]bool)
	selOf := make(map[*ast.Ident]*ast.SelectorExpr)
	for _, n := range nodes {
		ast.Inspect(n, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CallExpr:
				callee[unwrapFun(v.Fun)] = true
			case *ast.SelectorExpr:
				selOf[v.Sel] = v
			}
			return true
		})
	}

	type key struct {
		id   FuncID
		kind EdgeKind
	}
	seen := make(map[key]bool)
	var edges []Edge
	add := func(id FuncID, kind EdgeKind, pos token.Pos) {
		if _, ok := g.Prog.Decls[id]; !ok || seen[key{id, kind}] {
			return
		}
		seen[key{id, kind}] = true
		edges = append(edges, Edge{Callee: id, Kind: kind, Pos: pos})
	}
	for _, n := range nodes {
		ast.Inspect(n, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			fn, ok := info.Uses[id].(*types.Func)
			if !ok {
				return true
			}
			var expr ast.Expr = id
			if se := selOf[id]; se != nil {
				expr = se
			}
			kind := Ref
			if callee[expr] {
				kind = Static
			}
			if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
				dyn := Ref
				if kind == Static {
					dyn = Dynamic
				}
				for _, impl := range g.implementers(fn) {
					add(impl, dyn, id.Pos())
				}
				return true
			}
			add(FuncID(fn.Origin().FullName()), kind, id.Pos())
			return true
		})
	}
	return edges
}

// unwrapFun strips parentheses and explicit instantiation from a call's Fun.
func unwrapFun(e ast.Expr) ast.Expr {
	for {
		switch v := e.(type) {
		case *ast.ParenExpr:
			e = v.X
		case *ast.IndexExpr:
			e = v.X
		case *ast.IndexListExpr:
			e = v.X
		default:
			return e
		}
	}
}

// implementers returns the in-scope concrete methods an interface method call
// may dispatch to: those of the same name whose receiver type T (or *T)
// implements the interface. Generic receivers or interfaces, which
// types.Implements cannot judge uninstantiated, match by name alone.
func (g *Graph) implementers(abstract *types.Func) []FuncID {
	if c, ok := g.implCache[abstract]; ok {
		return c
	}
	recvT := abstract.Signature().Recv().Type()
	iface, _ := recvT.Underlying().(*types.Interface)
	genericIface := isGenericNamed(recvT)
	var out []FuncID
	for _, id := range g.methodsByName[abstract.Name()] {
		n := recvNamed(g.Prog.objs[id])
		switch {
		case n == nil:
			continue
		case iface == nil || genericIface || n.TypeParams().Len() > 0:
			out = append(out, id)
		case types.Implements(n, iface) || types.Implements(types.NewPointer(n), iface):
			out = append(out, id)
		}
	}
	g.implCache[abstract] = out
	return out
}

func isGenericNamed(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0
}

// Reach returns every node reachable from roots following edges whose kind
// satisfies follow.
func (g *Graph) Reach(roots []FuncID, follow func(EdgeKind) bool) map[FuncID]bool {
	seen := make(map[FuncID]bool, len(roots))
	queue := slices.Clone(roots)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, e := range g.Out[id] {
			if follow(e.Kind) && !seen[e.Callee] {
				queue = append(queue, e.Callee)
			}
		}
	}
	return seen
}

// Tree lays the call graph reachable from entry out as a breadth-first
// spanning tree: each function is expanded once, at its shortest call
// distance from the entry, and every later call to it is a leaf named with a
// " (↺)" suffix. Each node's Approximation is the total body complexity of the
// distinct functions it can reach by calls (itself included) and its Detail
// the population standard deviation of its children's Approximations; both are
// final, so Transform leaves them alone. It returns nil if entry matches no
// function; with several matches it roots the tree at the first.
func (g *Graph) Tree(entry string) *WaveletNode {
	roots := g.Prog.EntryFuncs(entry)
	if len(roots) == 0 {
		return nil
	}
	p := g.Prog
	energy := g.reachEnergy()
	mk := func(id FuncID, repeat bool) *WaveletNode {
		name := p.Name(id)
		if repeat {
			name += " (↺)"
		}
		return &WaveletNode{
			ASTNode:       p.Decls[id],
			Name:          name,
			Type:          "*ast.FuncDecl",
			Approximation: energy[id],
			ID:            id,
			repeat:        repeat,
			final:         true,
		}
	}
	root := mk(roots[0], false)
	claimed := map[FuncID]bool{roots[0]: true}
	queue := []*WaveletNode{root}
	for len(queue) > 0 {
		wn := queue[0]
		queue = queue[1:]
		added := make(map[FuncID]bool)
		for _, e := range g.Out[wn.ID] {
			if !isCall(e.Kind) || added[e.Callee] {
				continue
			}
			added[e.Callee] = true
			if claimed[e.Callee] {
				wn.Children = append(wn.Children, mk(e.Callee, true))
				continue
			}
			claimed[e.Callee] = true
			child := mk(e.Callee, false)
			wn.Children = append(wn.Children, child)
			queue = append(queue, child)
		}
		wn.Detail = stddev(wn.Children)
	}
	return root
}

func stddev(nodes []*WaveletNode) float64 {
	if len(nodes) == 0 {
		return 0
	}
	var sum float64
	for _, n := range nodes {
		sum += n.Approximation
	}
	mean := sum / float64(len(nodes))
	var v float64
	for _, n := range nodes {
		d := n.Approximation - mean
		v += d * d
	}
	return math.Sqrt(v / float64(len(nodes)))
}

// reachEnergy computes, for every declared function, the sum of
// bodyComplexity over the distinct functions reachable from it by calls,
// itself included. It condenses strongly connected components (Tarjan, which
// emits callees' components first) and unions reachability bitsets bottom-up.
func (g *Graph) reachEnergy() map[FuncID]float64 {
	if g.energy != nil {
		return g.energy
	}
	p := g.Prog
	idx := make(map[FuncID]int, len(p.ids))
	local := make([]float64, len(p.ids))
	for i, id := range p.ids {
		idx[id] = i
		local[i] = bodyComplexity(p.Decls[id])
	}
	n := len(p.ids)
	succ := make([][]int, n)
	for i, id := range p.ids {
		for _, e := range g.Out[id] {
			if j, ok := idx[e.Callee]; ok && isCall(e.Kind) {
				succ[i] = append(succ[i], j)
			}
		}
	}

	words := (n + 63) / 64
	comp := make([]int, n)
	for i := range comp {
		comp[i] = -1
	}
	var compSets [][]uint64
	index := make([]int, n)
	low := make([]int, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = -1
	}
	var stack []int
	counter := 0
	var strong func(v int)
	strong = func(v int) {
		index[v], low[v] = counter, counter
		counter++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range succ[v] {
			if index[w] < 0 {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		c := len(compSets)
		set := make([]uint64, words)
		var members []int
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			comp[w] = c
			members = append(members, w)
			set[w/64] |= 1 << (w % 64)
			if w == v {
				break
			}
		}
		for _, m := range members {
			for _, w := range succ[m] {
				if cw := comp[w]; cw != c {
					for k, word := range compSets[cw] {
						set[k] |= word
					}
				}
			}
		}
		compSets = append(compSets, set)
	}
	for v := range n {
		if index[v] < 0 {
			strong(v)
		}
	}

	compEnergy := make([]float64, len(compSets))
	for c, set := range compSets {
		var e float64
		for k, word := range set {
			for word != 0 {
				b := bits.TrailingZeros64(word)
				e += local[k*64+b]
				word &^= 1 << b
			}
		}
		compEnergy[c] = e
	}
	g.energy = make(map[FuncID]float64, n)
	for i, id := range p.ids {
		g.energy[id] = compEnergy[comp[i]]
	}
	return g.energy
}

// FanIn counts, for each function reachable by calls from roots, the distinct
// reachable functions that call it, keyed by display name (names shared by
// functions in same-named packages are summed).
func (g *Graph) FanIn(roots []FuncID) map[string]int {
	reached := g.Reach(roots, isCall)
	callers := make(map[FuncID]map[FuncID]bool)
	for id := range reached {
		for _, e := range g.Out[id] {
			if !isCall(e.Kind) || e.Callee == id {
				continue
			}
			if callers[e.Callee] == nil {
				callers[e.Callee] = make(map[FuncID]bool)
			}
			callers[e.Callee][id] = true
		}
	}
	out := make(map[string]int, len(callers))
	for id, set := range callers {
		out[g.Prog.Name(id)] += len(set)
	}
	return out
}
