package astwavelet

import (
	"encoding/json"
	"go/token"
	"strings"
	"testing"

	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const fixtureMod = "github.com/paulstuart/go-ast-wavelet/astwavelet/testdata/"

func analyzeFixture(t *testing.T, name string) *Report {
	t.Helper()
	r, err := Analyze("testdata/"+name, "main")
	if err != nil {
		t.Fatalf("Analyze(%s): %v", name, err)
	}
	return r
}

// buckets maps each reported name and ID to its bucket.
func buckets(r *Report) map[string]string {
	out := make(map[string]string)
	put := func(bucket string, refs []FuncRef) {
		for _, f := range refs {
			out[f.Name] = bucket
			out[string(f.ID)] = bucket
		}
	}
	put("called", r.DeadCode.Called)
	put("referenced", r.DeadCode.Referenced)
	put("iface", r.DeadCode.InterfaceSatisfying)
	put("unreachable", r.DeadCode.Unreachable)
	return out
}

func expectBuckets(t *testing.T, r *Report, want map[string]string) {
	t.Helper()
	got := buckets(r)
	for name, b := range want {
		if got[name] != b {
			t.Errorf("%s: bucket %q, want %q", name, got[name], b)
		}
	}
}

// Every declaration appears in exactly one bucket, once.
func checkPartition(t *testing.T, name string, r *Report) {
	t.Helper()
	p, err := LoadProgram("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, id := range p.IDs() {
		if !isInit(id) {
			want++
		}
	}
	seen := make(map[posKey]bool)
	d := r.DeadCode
	for _, refs := range [][]FuncRef{d.Called, d.Referenced, d.InterfaceSatisfying, d.Unreachable} {
		for _, f := range refs {
			pos := posKey{f.File, f.Line}
			if seen[pos] {
				t.Errorf("%s: %s reported twice", name, f.Name)
			}
			seen[pos] = true
		}
	}
	if len(seen) != want {
		t.Errorf("%s: %d declarations reported, want %d", name, len(seen), want)
	}
}

func TestMultiPackage(t *testing.T) {
	r := analyzeFixture(t, "multipkg")
	checkPartition(t, "multipkg", r)
	expectBuckets(t, r, map[string]string{
		"main.main":      "called",
		"main.local":     "called",
		"sub.F":          "called",
		"sub.g":          "called",
		"main.deadLocal": "unreachable",
		"sub.Dead":       "unreachable",
	})
}

func TestCollidingNames(t *testing.T) {
	r := analyzeFixture(t, "collide")
	checkPartition(t, "collide", r)
	a, b := fixtureMod+"collide/a/util", fixtureMod+"collide/b/util"
	expectBuckets(t, r, map[string]string{
		a + ".Helper":                 "called",
		a + ".helper":                 "called",
		b + ".Helper":                 "unreachable",
		b + ".helper":                 "unreachable",
		"(" + a + ".Config).Validate": "unreachable",
		"(" + b + ".Config).Validate": "called",
	})
}

func TestValueReferencesAreTraversed(t *testing.T) {
	r := analyzeFixture(t, "valueref")
	checkPartition(t, "valueref", r)
	expectBuckets(t, r, map[string]string{
		"main.handle":  "referenced",
		"main.helper":  "referenced",
		"main.fromVar": "referenced",
		"main.unused":  "unreachable",
	})
}

func TestInterfaceDispatch(t *testing.T) {
	r := analyzeFixture(t, "iface")
	checkPartition(t, "iface", r)
	expectBuckets(t, r, map[string]string{
		"main.Square.Area": "called",
		"main.Circle.Area": "called",
		"main.Rock.Area":   "unreachable",
	})
}

func TestExternalInterfaceMethods(t *testing.T) {
	r := analyzeFixture(t, "stringer")
	checkPartition(t, "stringer", r)
	expectBuckets(t, r, map[string]string{
		"main.T.String": "iface",
		"main.T.Name":   "unreachable",
	})
	for _, f := range r.DeadCode.InterfaceSatisfying {
		if f.Name == "main.T.String" && f.Via != "fmt.Stringer" {
			t.Errorf("String via %q, want fmt.Stringer", f.Via)
		}
	}
}

func TestFieldAccessIsNotAReference(t *testing.T) {
	r := analyzeFixture(t, "fields")
	expectBuckets(t, r, map[string]string{"main.Dir": "unreachable"})
}

func TestInitRoots(t *testing.T) {
	r := analyzeFixture(t, "initroots")
	checkPartition(t, "initroots", r)
	expectBuckets(t, r, map[string]string{
		"main.fromVar":  "called",
		"main.fromInit": "called",
	})
}

func TestGenerics(t *testing.T) {
	r := analyzeFixture(t, "generic")
	checkPartition(t, "generic", r)
	expectBuckets(t, r, map[string]string{
		"main.Map":        "called",
		"main.double":     "referenced",
		"main.Box.Get":    "called",
		"main.Box.Unused": "unreachable",
	})
}

func TestDiamondTreeAndFanIn(t *testing.T) {
	r := analyzeFixture(t, "diamond")
	if got := r.FanIn["main.D"]; got != 2 {
		t.Errorf("FanIn[main.D] = %d, want 2", got)
	}
	if got := r.FanIn["main.E"]; got != 2 { // D and F
		t.Errorf("FanIn[main.E] = %d, want 2", got)
	}

	p, err := LoadProgram("testdata/diamond")
	if err != nil {
		t.Fatal(err)
	}
	root := p.Graph().Tree("main")
	expanded, repeats := map[string]int{}, map[string]int{}
	var walk func(*WaveletNode)
	walk = func(wn *WaveletNode) {
		if wn.repeat {
			repeats[p.Name(wn.ID)]++
		} else {
			expanded[wn.Name]++
		}
		for _, c := range wn.Children {
			walk(c)
		}
	}
	walk(root)
	for name, n := range expanded {
		if n != 1 {
			t.Errorf("%s expanded %d times, want 1", name, n)
		}
	}
	if repeats["main.D"] != 1 {
		t.Errorf("main.D repeat leaves = %d, want 1", repeats["main.D"])
	}

	// main's energy counts each reachable body exactly once.
	var sum float64
	for _, id := range p.IDs() {
		sum += bodyComplexity(p.Decls[id])
	}
	if root.Approximation != sum {
		t.Errorf("root Approximation = %v, want %v (each function once)", root.Approximation, sum)
	}
	// Transform must not disturb precomputed call-graph coefficients.
	before := root.Approximation
	root.Transform()
	if root.Approximation != before {
		t.Errorf("Transform changed a call-graph node: %v -> %v", before, root.Approximation)
	}

	// E and F share a strongly connected component, so the same energy.
	energy := p.Graph().reachEnergy()
	e, f := energy[FuncID(fixtureMod+"diamond.E")], energy[FuncID(fixtureMod+"diamond.F")]
	if e != f || e == 0 {
		t.Errorf("energy E=%v F=%v, want equal and non-zero", e, f)
	}
	for _, n := range r.CallGraph {
		if n.Name == "main.D (↺)" {
			t.Errorf("repeat leaf listed in CallGraph")
		}
	}
}

func TestEntryFuncs(t *testing.T) {
	p, err := LoadProgram("../samples/simple")
	if err != nil {
		t.Fatal(err)
	}
	for entry, want := range map[string]string{
		"main":       "main.main",
		"Worker.Run": "main.Worker.Run",
		"util.Greet": "util.Greet",
		"Greet":      "util.Greet", // not in the entry package: falls back
	} {
		ids := p.EntryFuncs(entry)
		if len(ids) != 1 || p.Name(ids[0]) != want {
			names := make([]string, len(ids))
			for i, id := range ids {
				names[i] = p.Name(id)
			}
			t.Errorf("EntryFuncs(%q) = %v, want [%s]", entry, names, want)
		}
	}
}

func TestDeprecatedWrappers(t *testing.T) {
	fset, files, index, err := LoadPackage("../samples/simple")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 || fset == nil {
		t.Fatal("LoadPackage returned no files")
	}
	root := BuildCallGraph("main", index, fset)
	if root == nil || root.Name != "main.main" {
		t.Fatalf("BuildCallGraph root = %+v", root)
	}
	if BuildCallGraph("nosuch", index, fset) != nil {
		t.Error("BuildCallGraph(nosuch) != nil")
	}

	_, _, dirIdx, err := LoadDir("../samples/simple")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range dirIdx.IDs() {
		if dirIdx.owner[id].Name == "util" {
			t.Errorf("LoadDir indexed imported package function %s", dirIdx.Name(id))
		}
	}
}

func TestDeterministic(t *testing.T) {
	var first []byte
	for i := range 20 {
		r := analyzeFixture(t, "multipkg")
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = b
		} else if string(b) != string(first) {
			t.Fatalf("run %d differs from run 0", i)
		}
	}
}

// TestUnreachableIsSoundAgainstRTA checks the safety invariant: nothing we
// call unreachable is reachable according to RTA (x/tools), which builds a
// precise call graph from main and the package initializers.
//
// One deliberate difference is excused: once a program reaches reflect method
// dispatch (reflect.Value.Method/MethodByName — fmt does), RTA treats every
// exported method of every type that gets a runtime type as reachable, the
// same rule the linker applies. This library does not model reflection, so
// exported methods are not checked against RTA in such programs.
func TestUnreachableIsSoundAgainstRTA(t *testing.T) {
	fixtures := []string{"testdata/multipkg", "testdata/collide", "testdata/valueref",
		"testdata/iface", "testdata/stringer", "testdata/fields", "testdata/initroots",
		"testdata/generic", "testdata/diamond", "../samples/simple"}
	for _, dir := range fixtures {
		t.Run(dir, func(t *testing.T) {
			r, err := Analyze(dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			live, reflective := rtaLivePositions(t, dir)
			for _, f := range r.DeadCode.Unreachable {
				if reflective && isExportedMethod(f.Name) {
					continue
				}
				if live[posKey{f.File, f.Line}] {
					t.Errorf("%s reported unreachable but RTA reaches it", f.Name)
				}
			}
		})
	}
}

type posKey struct {
	file string
	line int
}

// isExportedMethod reports whether a display name "pkg.Type.Method" names an
// exported method.
func isExportedMethod(name string) bool {
	parts := strings.Split(name, ".")
	return len(parts) == 3 && token.IsExported(parts[2])
}

// rtaLivePositions returns the source positions of the functions RTA reaches,
// and whether reflect method dispatch is among them.
func rtaLivePositions(t *testing.T, dir string) (live map[posKey]bool, reflective bool) {
	t.Helper()
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports |
			packages.NeedDeps | packages.NeedModule,
		Dir: dir,
	}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil || packages.PrintErrors(pkgs) > 0 {
		t.Fatalf("load %s: %v", dir, err)
	}
	prog, ssaPkgs := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	var roots []*ssa.Function
	for _, p := range ssautil.MainPackages(ssaPkgs) {
		roots = append(roots, p.Func("main"), p.Func("init"))
	}
	res := rta.Analyze(roots, false)
	live = make(map[posKey]bool)
	for fn := range res.Reachable {
		switch fn.String() {
		case "(reflect.Value).Method", "(reflect.Value).MethodByName":
			reflective = true
		}
		if o := fn.Origin(); o != nil {
			fn = o
		}
		if fn.Pos() == token.NoPos {
			continue
		}
		p := prog.Fset.Position(fn.Pos())
		live[posKey{p.Filename, p.Line}] = true
	}
	return live, reflective
}
