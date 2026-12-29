# go-ast-wavelet

## Status: Retired Experiment

This project asked whether wavelet transforms can tell you something useful about Go code that simpler methods can't. **For clone detection the answer was no, and nothing else here made a strong enough case to continue.** The code is left as a reference and is no longer developed.

The clone detection test used functions with the same name in Go 1.27 standard library packages that are deliberate near-copies of each other. Given a function from one package, how often does each method rank its counterpart in the other package first?

| Method | `strings` → `bytes` (48 pairs) | `types2` → `go/types` (431 pairs) |
|---|---|---|
| Haar wavelet fingerprint | 58% | 91% |
| Same per-line scores, no wavelet | 60% | 91% |
| Counts of AST node types | **85%** | **98%** |

The wavelet step added nothing, and counting node types did better. This was a small pilot covering functions of 6+ lines.

Other reasons for stopping:

- **Dense region detection was never tested against a simpler method** such as a moving average. Go's parser already gives exact function and type boundaries, so there was less for wavelets to find than in plain text.
- **The call graph matches calls by name and starts from `main`**, so it misses handlers registered as values. In Caddy it reached 3 functions; a type-aware prototype that started from every function scored 2,236.

**Warning:** the call graph on `main` expands a shared function again for every path that reaches it. On large or unusual codebases this can grow exponentially, and the analysis can hang or run out of memory. If you need the call graph, use the [`v0.1.0`](https://github.com/paulstuart/go-ast-wavelet/tree/v0.1.0) tag, which resolves calls by type and expands each function once. That tag doesn't have the later signal analysis fixes on `main`.

Use these instead:

- Dead code: [`deadcode`](https://pkg.go.dev/golang.org/x/tools/cmd/deadcode)
- Clones: [`dupl`](https://github.com/mibk/dupl)
- Function complexity: [`gocognit`](https://github.com/uudashr/gocognit)

Two things may still be useful: [WAVELETS.md](WAVELETS.md), a plain-language introduction to wavelets, and [COMPLEXITY_CLIFFS.md](COMPLEXITY_CLIFFS.md), a plan for testing the one idea here that needs no wavelets.

The rest of this README describes the project as it was built.

---

## What It Does

Multi-resolution structural analysis of Go codebases using wavelet transforms and wavelet-inspired call graph metrics. Surfaces complexity hotspots, dense and quiet regions, dead code, refactoring candidates, and engineering risk metrics — and exposes everything as an MCP server any LLM can call.

Inspired by [WaveScope](https://yogthos.net/posts/2026-06-02-wavescope.html) and [wavescope-mcp](https://github.com/yogthos/wavescope-mcp), which apply wavelet analysis to source text for LLM context efficiency. This project extends the idea to the structured domain of Go ASTs and semantic call graphs.

---

## Why wavelets on code?

Traditional complexity metrics (cyclomatic complexity, lines of code, nesting depth) are usually reported at one scale: one number per function. Wavelet analysis is inherently *multi-resolution*: the same signal viewed at scale 2 shows features about the size of a statement; at scale 16, about the size of a function; at scale 64, about the size of a file section. Each scale reveals different patterns.

Applied to a codebase, this lets you ask:

- *Fine scale*: which statements are structural outliers?
- *Medium scale*: which function-sized regions are unusually dense?
- *Coarse scale*: which large sections of a file are dense, and where are the quiet gaps between them?

---

## Architecture

```
Go Source Files
       │
  go/packages ──────── multi-package loader (follows imports within module)
       │
  FuncIndex + []*ast.File
       │
       ├─── Call Graph ─────────────────────────────────────────────────┐
       │    BuildCallGraph("main", index, fset)                         │
       │         │                                                      │
       │    Haar-inspired tree transform (bottom-up)                    │
       │    Approximation = subtree energy                              │
       │    Detail        = sibling heterogeneity                       │
       │         │                                                      │
       │    ┌────┴──────────────────────┐                               │
       │    │ Fan-in · Cliffs · Exports │                               │
       │    └───────────────────────────┘                               │
       │                                                                │
       │    Dead Code ──────────────── reachable via call edges         │
       │    computeDeadCode()           referenced as values (FuncMap)  │
       │                                unreachable                     │
       │                                                                │
       └─── Per-Line Signal ────────────────────────────────────────────┘
            BuildLineSignal(file, fset)
                 │
                 ├── Ricker CWT ── 8 scales ── peak detection ── band classification
                 │   fine (1-2) · medium (4-16) · coarse (32-128)
                 │
                 └── Haar DWT ── multi-level ── per-line irregularity back-projection
                      │
                 Function fingerprints ── cosine similarity ── structural clones
```

---

## Analysis capabilities

### Call graph complexity

Builds a call graph rooted at the entry point (typically `main`), following call edges across all packages in the module. Each function node carries two values computed bottom-up, inspired by the [Haar transform](https://en.wikipedia.org/wiki/Haar_wavelet) but not strictly a wavelet transform (it sums where Haar averages, and cannot be inverted):

- **Approximation** (reported as Complexity): total structural energy of the function plus everything it transitively calls. A callee reached by several paths is counted once per path. A high score means an expensive subtree — the most important functions to understand before making changes.
- **Detail** (reported as Entropy): population standard deviation of direct callees' approximations. A high score means the function's children are structurally heterogeneous — some trivial, some complex. This is the primary refactoring signal: the function may be doing too many things at different levels of abstraction.

The call graph loader uses [`golang.org/x/tools/go/packages`](https://pkg.go.dev/golang.org/x/tools/go/packages) to follow imports within the module; the standard library and external dependencies are excluded. Calls are resolved by name, without type information, so functions or methods that share a name can be confused; the resolution step is designed as a seam for upgrading to full type-aware analysis via [`golang.org/x/tools/go/callgraph`](https://pkg.go.dev/golang.org/x/tools/go/callgraph).

### Dense and quiet region detection

Converts each source file to a per-line numeric signal by summing the structural weight of every AST node that starts on that line. Each file is analyzed on its own. This differs from keyword-weight scoring (the approach used by WaveScope) in that it uses the actual parsed structure rather than text patterns.

The [Ricker (Mexican hat) wavelet](https://en.wikipedia.org/wiki/Mexican_hat_wavelet) is then convolved with the signal at eight scales (1, 2, 4, 8, 16, 32, 64, 128 lines) using the Continuous Wavelet Transform. Local maxima of the coefficient's magnitude, after cross-scale ridge collapse, are classified into three bands by the rough size of the region:

| Band | Scales (lines) | Roughly the size of |
|------|--------|---------|
| fine | 1–2 | A statement |
| medium | 4–16 | A function or type |
| coarse | 32–128 | A section of a file |

Each result is the **center** of a region, not its edge. A positive coefficient marks code denser than its surroundings; a negative one marks a quiet gap. To split a file for LLM context, don't cut at a positive line: take a negative one and move to the nearest declaration start. Wide scales need long files, so coarse results are rare below about 300 lines.

### Per-line irregularity

A multi-level [Haar DWT](https://en.wikipedia.org/wiki/Discrete_wavelet_transform) (up to 8 levels) on the per-line signal produces detail coefficients at each scale. These are back-projected to individual lines: a line with high irregularity sits in a region that changes structural character at one or more scales. These are natural focal points for code review — lines that sit at the intersection of multiple structural transitions.

### Dead code detection

Classifies every function in the package, and in the same-module packages it imports, into three categories starting from the entry point:

**Called** — reachable via call edges. Keep.

**Referenced** — reached only indirectly: used as a *value* (registered in `template.FuncMap`, passed to `http.HandleFunc`, assigned to a function-typed variable), run by an `init` function or a package-level variable initializer, or called by another referenced function. These may run even though there is no call path from the entry point.

**Unreachable** — not called and not referenced. These are deletion candidates, not proof: matching is by name, and use from tests, other modules, reflection, or templates that call methods is not seen.

Before deleting anything, confirm with the Go team's [`deadcode`](https://pkg.go.dev/golang.org/x/tools/cmd/deadcode) tool, which uses full type information and also handles functions passed as values. What this analysis adds is the called/referenced split, which shows which functions are only reachable indirectly.

### Structural clone detection

Each function's source lines are extracted as a 1D complexity signal, resampled to 32 points for length-independent comparison, and then Haar-decomposed at 5 levels. The concatenated detail coefficients (31 values) are L2-normalized to a unit vector — a multi-scale structural fingerprint.

[Cosine similarity](https://en.wikipedia.org/wiki/Cosine_similarity) between pairs of fingerprints measures structural resemblance: how similar is the rhythm of control flow and complexity changes, independent of identifier names or exact code. Scores range from -1 to 1. A score ≥ 0.90 indicates similar structural rhythm; ≥ 0.98 indicates a near-identical pattern.

This detects *structural clones* — functions that follow the same pattern of simple and complex operations. It does not detect semantic clones (functions that do the same thing through structurally different code). For full clone detection, structural fingerprinting can serve as a fast pre-filter before more expensive semantic analysis.

For background on code clone taxonomy and detection approaches, see:

- Roy, C.K., Cordy, J.R., Koschke, R. (2009). [Comparison and Evaluation of Code Clone Detection Techniques and Tools: A Qualitative Approach](https://doi.org/10.1016/j.scico.2009.02.007). *Science of Computer Programming*.
- Jiang, L. et al. (2007). [DECKARD: Scalable and Accurate Tree-based Detection of Code Clones](https://doi.org/10.1109/ICSE.2007.30). *ICSE*. (AST-based; compares vectors that characterize syntax trees.)

### Engineering metrics

Derived from the call graph:

**Fan-in** — how many distinct functions within the call graph call each function. High fan-in combined with high complexity identifies the most dangerous functions to change: a bug can affect every caller. This is related to the coupling/cohesion analysis introduced by [Stevens, Myers, and Constantine (1974)](https://doi.org/10.1147/sj.132.0115).

**Exported API hotspots** — the exported subset of the call graph ranked by total complexity. High-complexity exported functions place a cognitive and reliability burden on every consumer of the package.

**Complexity cliffs** — functions where the ratio of total subtree complexity to body-only complexity is high. The caller sees a short, apparently cheap function; one call deeper is an expensive subtree. These are where "simple" changes cause surprising failures. The cliff ratio is `Approximation / LocalComplexity`; ratios ≥ 5 are reported, ≥ 10 warrant documentation or renaming to make the cost visible.

---

## MCP server

The `cmd/mcp` binary exposes all analysis capabilities as [Model Context Protocol](https://modelcontextprotocol.io/) tools, callable by any MCP-compatible LLM (Claude, Cursor, etc.).

### Install

```bash
go install github.com/paulstuart/go-ast-wavelet/cmd/mcp@latest
```

### Register with Claude Code

Add to `~/.claude/settings.json`:

```json
{
  "mcpServers": {
    "go-ast-wavelet": {
      "command": "mcp",
      "args": [],
      "type": "stdio"
    }
  }
}
```

### Tools

#### `analyze_package`

Full analysis: call graph with Complexity and Entropy per function, plus per-line irregularity hotspots.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `entry` | string | `"main"` | Entry function name |

#### `refactor_candidates`

Functions whose direct callees span a wide complexity range (high Entropy).

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `entry` | string | `"main"` | Entry function name |
| `min_entropy` | float | `1.0` | Minimum Entropy to include |

#### `structural_boundaries`

Dense regions and quiet gaps detected by Ricker CWT, each reported by its center line (not its edge). Returns the 30 strongest across all bands; the `band` filter is applied to those.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `band` | string | all | Filter to `"fine"`, `"medium"`, or `"coarse"` |

#### `find_similar_functions`

Pairs of functions with similar Haar wavelet fingerprints — structural clone candidates.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `threshold` | float | `0.90` | Cosine similarity threshold (-1 to 1) |

#### `dead_code_analysis`

Classifies every function as `called`, `referenced` (reached indirectly — FuncMap, callback, init, package variable), or `unreachable`.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `entry` | string | `"main"` | Entry function name |

#### `engineering_metrics`

Fan-in, exported API hotspots, and complexity cliffs.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `dir` | string | required | Path to Go package directory |
| `entry` | string | `"main"` | Entry function name |
| `cliff_ratio` | float | `5.0` | Minimum subtree/surface ratio to report |

---

## Claude Code slash command

A `/wavelet-analyze` command is included at `.claude/commands/wavelet-analyze.md`. It instructs Claude to run the MCP tools in sequence, interpret the results, and produce a structured report with refactoring priorities, dead code findings, engineering risks, and consolidation candidates.

Usage:

```
/wavelet-analyze ./path/to/package [entry-function]
```

---

## Package structure

```
astwavelet/
  analyze.go       — Analyze() entry point; Report struct
  callgraph.go     — LoadPackage, BuildCallGraph, FuncIndex
  cwt.go           — Ricker CWT, peak detection, band classification
  haar.go          — multi-level Haar DWT, per-line irregularity
  metrics.go       — fan-in, exported hotspots, complexity cliffs
  reachability.go  — dead code classification, including indirect references
  signal.go        — per-line complexity signal from AST positions
  similarity.go    — Haar fingerprints, cosine similarity, clone detection
  transform.go     — WaveletNode tree, BaselineComplexity, Haar-inspired tree transform

cmd/mcp/
  main.go          — MCP server (6 tools)

samples/simple/    — demo package with multi-package structure
```

---

## Further reading

### Wavelet analysis

- Mallat, S. (1989). [A Theory for Multiresolution Signal Decomposition: The Wavelet Representation](https://doi.org/10.1109/34.192463). *IEEE TPAMI*. — The foundational multiresolution paper.
- Torrence, C. and Compo, G.P. (1998). [A Practical Guide to Wavelet Analysis](https://doi.org/10.1175/1520-0477(1998)079%3C0061:APGTWA%3E2.0.CO;2). *BAMS*. — The most accessible practical reference for CWT implementation.
- Daubechies, I. (1992). [Ten Lectures on Wavelets](https://doi.org/10.1137/1.9781611970104). SIAM. — The standard graduate reference.
- [Haar wavelet — Wikipedia](https://en.wikipedia.org/wiki/Haar_wavelet) — accessible introduction to the DWT used here.
- [Mexican hat wavelet — Wikipedia](https://en.wikipedia.org/wiki/Mexican_hat_wavelet) — the Ricker wavelet used by the CWT to find dense and quiet regions.

### Code complexity

- McCabe, T.J. (1976). [A Complexity Measure](https://doi.org/10.1109/TSE.1976.233837). *IEEE TSE*. — Cyclomatic complexity, the classic single-number-per-function metric.
- Halstead, M.H. (1977). *Elements of Software Science*. Elsevier. — Halstead complexity metrics; another single-scale predecessor.

### Code clones

- Roy, C.K., Cordy, J.R., Koschke, R. (2009). [Comparison and Evaluation of Code Clone Detection Techniques and Tools: A Qualitative Approach](https://doi.org/10.1016/j.scico.2009.02.007). *Science of Computer Programming*. — Survey of the four clone types (exact, renamed, near-miss, semantic).
- Jiang, L. et al. (2007). [DECKARD: Scalable and Accurate Tree-based Detection of Code Clones](https://doi.org/10.1109/ICSE.2007.30). *ICSE*. — Tree-based clone detection; a related approach that also compares vectors derived from the AST.
- Kamiya, T. et al. (2002). [CCFinder: A Multilinguistic Token-based Code Clone Detection System](https://doi.org/10.1109/TSE.2002.1019480). *IEEE TSE*. — Token-based approach; a complement to structural fingerprinting.

### Call graphs and program analysis

- Ryder, B.G. (1979). [Constructing the Call Graph of a Program](https://doi.org/10.1109/TSE.1979.234183). *IEEE TSE*. — Original call graph construction algorithms.
- Grove, D. and Chambers, C. (2001). [A Framework for Call Graph Construction Algorithms](https://doi.org/10.1145/506315.506316). *TOPLAS*. — Compares CHA, RTA, and other call graph algorithms.
- [`golang.org/x/tools/go/callgraph`](https://pkg.go.dev/golang.org/x/tools/go/callgraph) — the Go implementation of CHA/RTA/pointer-analysis call graphs; the natural upgrade path from the name-based resolution used here.

### Software metrics and coupling

- Stevens, W., Myers, G., and Constantine, L. (1974). [Structured Design](https://doi.org/10.1147/sj.132.0115). *IBM Systems Journal*. — Introduced coupling and cohesion; the conceptual foundation for fan-in analysis.
- Card, D.N. and Glass, R.L. (1990). *Measuring Software Design Quality*. Prentice Hall. — Covers fan-in/fan-out and their relationship to defect rates.

### LLM context and code navigation

- [WaveScope blog post](https://yogthos.net/posts/2026-06-02-wavescope.html) — the direct inspiration; explains the multi-resolution LLM navigation concept.
- [wavescope-mcp](https://github.com/yogthos/wavescope-mcp) — the original TypeScript MCP implementation using text-based signals.
- [Model Context Protocol specification](https://modelcontextprotocol.io/specification) — MCP protocol reference.
- [mark3labs/mcp-go](https://github.com/mark3labs/mcp-go) — the Go MCP library used by this project.
