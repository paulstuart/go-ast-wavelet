package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"log"
	"path/filepath"
	"sort"

	"github.com/paulstuart/go-ast-wavelet/astwavelet"
)

const sampleDir = "samples/simple"

func main() {
	fset, files, index, err := astwavelet.LoadPackage(sampleDir)
	if err != nil {
		log.Fatalf("load error: %v", err)
	}

	callGraphAnalysis(fset, index)
	fmt.Println()
	signalAnalysis(fset, files)
}

// callGraphAnalysis walks the call graph from main and applies the tree-based
// wavelet transform to the resulting call hierarchy.
func callGraphAnalysis(fset *token.FileSet, index astwavelet.FuncIndex) {
	root := astwavelet.BuildCallGraph("main", index, fset)
	if root == nil {
		log.Fatal("no main function found in index")
	}
	root.Transform()

	type entry struct {
		name   string
		line   int
		approx float64
		detail float64
		depth  int
	}

	var rows []entry
	var collect func(*astwavelet.WaveletNode, int)
	collect = func(wn *astwavelet.WaveletNode, depth int) {
		if wn == nil {
			return
		}
		pos := fset.Position(wn.ASTNode.Pos())
		rows = append(rows, entry{
			name:   wn.Name,
			line:   pos.Line,
			approx: wn.Approximation,
			detail: wn.Detail,
			depth:  depth,
		})
		for _, child := range wn.Children {
			collect(child, depth+1)
		}
	}
	collect(root, 0)

	sort.Slice(rows, func(i, j int) bool {
		return rows[i].approx > rows[j].approx
	})

	fmt.Println("=== CALL GRAPH ANALYSIS: Subtree Energy & Sibling Heterogeneity ===")
	fmt.Printf("%-28s %5s  %10s  %10s  %s\n", "Function", "Line", "Approx", "Detail", "Depth")
	fmt.Println(repeat("-", 70))
	for _, r := range rows {
		fmt.Printf("%-28s %5d  %10.2f  %10.2f  %d\n",
			r.name, r.line, r.approx, r.detail, r.depth)
	}
}

// signalAnalysis applies Ricker CWT and Haar DWT to each file's per-line
// signal and prints the strongest results across the package.
func signalAnalysis(fset *token.FileSet, files []*ast.File) {
	boundaries, hotspots := astwavelet.AnalyzeSignals(files, fset)

	fmt.Println("=== SIGNAL ANALYSIS: Structural Boundaries (Ricker CWT) ===")
	fmt.Printf("%-20s  %-8s  %-10s  %s\n", "Location", "Band", "Coeff", "Scale")
	fmt.Println(repeat("-", 50))
	for _, b := range boundaries[:min(len(boundaries), 20)] {
		fmt.Printf("%-20s  %-8s  %+-10.4f  %.0f\n", location(b.File, b.Line), b.Band, b.Coeff, b.Scale)
	}

	fmt.Println()
	fmt.Println("=== SIGNAL ANALYSIS: Per-Line Irregularity (Haar DWT) ===")
	fmt.Printf("%-20s  %s\n", "Location", "Irregularity")
	fmt.Println(repeat("-", 36))
	for _, h := range hotspots[:min(len(hotspots), 15)] {
		fmt.Printf("%-20s  %.4f\n", location(h.File, h.Line), h.Irregularity)
	}
}

func location(file string, line int) string {
	return fmt.Sprintf("%s:%d", filepath.Base(file), line)
}

func repeat(s string, n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = s[0]
	}
	return string(out)
}
