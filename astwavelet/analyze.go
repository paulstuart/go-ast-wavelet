package astwavelet

import (
	"go/ast"
	"go/token"
	"math"
	"sort"
)

// Report is the structured output of a full wavelet analysis run.
type Report struct {
	Dir        string
	EntryPoint string

	// CallGraph lists every reachable function, ordered by Complexity descending.
	// Complexity = total subtree energy (the function plus everything it calls).
	// Entropy = sibling heterogeneity (how varied the direct callees are).
	CallGraph []CallNode

	// FanIn maps each function name to the number of distinct functions that
	// call it within the call graph. High fan-in + high complexity = fragile.
	FanIn map[string]int

	// ExportedHotspots is the exported subset of CallGraph, sorted by Complexity.
	// These represent the API surface complexity burden placed on callers.
	ExportedHotspots []CallNode

	// ComplexityCliffs are functions whose call subtree is disproportionately
	// more expensive than their own body. The surface looks simple; one call
	// away is a complexity explosion.
	ComplexityCliffs []ComplexityCliff

	// Boundaries are regions that stand out from their surroundings, detected
	// by Ricker CWT and located by their centers, not their edges. Band is the
	// rough size of the region in lines: fine (1-2), medium (4-16), coarse
	// (32-128).
	Boundaries []Boundary

	// LineHotspots are the highest-irregularity lines from the Haar DWT.
	LineHotspots []LineHotspot

	// SimilarFunctions are pairs of functions whose structural fingerprints
	// exceed 0.90 cosine similarity — structural clone candidates.
	SimilarFunctions []SimilarPair

	// DeadCode classifies every function as called, referenced-only, or unreachable.
	// Referenced-only covers functions reached indirectly, such as template
	// FuncMap entries and callbacks.
	DeadCode DeadCodeReport
}

// CallNode is one function in the call graph.
type CallNode struct {
	Name           string
	File           string
	Line           int
	Depth          int
	LocalComplexity float64 // body complexity only, excluding callees
	Complexity     float64  // Approximation: total subtree energy
	Entropy        float64  // Detail: sibling heterogeneity
}

// Boundary marks the center of a region that differs from its surroundings.
// Coeff is positive for a dense region and negative for a quiet gap.
type Boundary struct {
	File  string
	Line  int // 1-indexed within File
	Band  string
	Scale float64
	Coeff float64
}

// LineHotspot is a source line with elevated structural irregularity.
type LineHotspot struct {
	File         string
	Line         int // 1-indexed within File
	Irregularity float64
}

// Analyze runs the full pipeline on the package at dir, starting the call
// graph from entryPoint (typically "main").
func Analyze(dir, entryPoint string) (*Report, error) {
	fset, files, index, err := LoadPackage(dir)
	if err != nil {
		return nil, err
	}

	report := &Report{Dir: dir, EntryPoint: entryPoint}

	// Build call graph and compute all tree-based metrics in one pass.
	root := BuildCallGraph(entryPoint, index, fset)
	if root != nil {
		root.Transform()
		report.CallGraph = collectCallNodes(root, fset)
		report.FanIn = computeFanIn(root)
		report.ExportedHotspots = filterExported(report.CallGraph)
		report.ComplexityCliffs = findComplexityCliffs(report.CallGraph, 5.0)

		// Dead code: the call graph's reachable set, then indirect references.
		called := collectCalledNames(root)
		report.DeadCode = computeDeadCode(files, index, fset, called)
	}

	// Signal analysis.
	report.Boundaries, report.LineHotspots = AnalyzeSignals(files, fset)

	// Structural similarity.
	fps := ComputeFingerprints(files, fset)
	report.SimilarFunctions = FindSimilarFunctions(fps, 0.90)

	return report, nil
}

func collectCallNodes(root *WaveletNode, fset *token.FileSet) []CallNode {
	var nodes []CallNode
	var collect func(*WaveletNode, int)
	collect = func(wn *WaveletNode, depth int) {
		if wn == nil {
			return
		}
		pos := fset.Position(wn.ASTNode.Pos())

		var local float64
		if fd, ok := wn.ASTNode.(*ast.FuncDecl); ok {
			local = bodyComplexity(fd)
		}

		nodes = append(nodes, CallNode{
			Name:            wn.Name,
			File:            pos.Filename,
			Line:            pos.Line,
			Depth:           depth,
			LocalComplexity: local,
			Complexity:      wn.Approximation,
			Entropy:         wn.Detail,
		})
		for _, child := range wn.Children {
			collect(child, depth+1)
		}
	}
	collect(root, 0)

	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Complexity > nodes[j].Complexity
	})
	return nodes
}

const (
	maxBoundaries   = 30
	maxLineHotspots = 20
)

// AnalyzeSignals finds Boundaries and LineHotspots in files, each
// ranked strongest first across all files. Every file is transformed on its
// own, so line numbers are relative to the file and structure in one file
// cannot influence scores in another.
func AnalyzeSignals(files []*ast.File, fset *token.FileSet) ([]Boundary, []LineHotspot) {
	var boundaries []Boundary
	var hotspots []LineHotspot

	for _, f := range files {
		name := fset.File(f.Pos()).Name()
		signal := BuildLineSignal(f, fset)

		cwt := ComputeCWT(signal, DefaultScales)
		for _, p := range DetectPeaks(cwt, 0.3, maxBoundaries, 2) {
			boundaries = append(boundaries, Boundary{
				File:  name,
				Line:  p.Line,
				Band:  p.Band.String(),
				Scale: p.Scale,
				Coeff: p.Coefficient,
			})
		}

		maxLevels := min(int(math.Log2(float64(len(signal)))), 8)
		decomp := HaarDecompose(signal, maxLevels)
		for i, s := range PerLineIrregularity(decomp, len(signal)) {
			if s > 0.05 {
				hotspots = append(hotspots, LineHotspot{File: name, Line: i + 1, Irregularity: s})
			}
		}
	}

	sort.SliceStable(boundaries, func(i, j int) bool {
		return math.Abs(boundaries[i].Coeff) > math.Abs(boundaries[j].Coeff)
	})
	sort.SliceStable(hotspots, func(i, j int) bool {
		return hotspots[i].Irregularity > hotspots[j].Irregularity
	})

	return boundaries[:min(len(boundaries), maxBoundaries)],
		hotspots[:min(len(hotspots), maxLineHotspots)]
}
