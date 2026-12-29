# Complexity Cliffs

A complexity cliff is a function that looks cheap but isn't: a few simple lines that set off a lot of code. This document covers the idea, why it might be useful, and how to find out cheaply whether it is.

**Status: unproven.** This is the one idea worth keeping from go-ast-wavelet, which has been retired. It doesn't use wavelets. If it gets built, it should be a new, small tool. The first step below is a test that could end the idea in an afternoon.

## The Domain

### What Existing Metrics Miss

Go already has good per-function metrics. `gocyclo` and `gocognit` tell you how hard a function's own body is to read. They say nothing about what happens when you call it.

```go
func (s *Store) Save(o Order) error {
    return s.sync(o)
}
```

Every per-function metric calls this trivial. If `sync` retries, takes locks, writes to three tables, and publishes an event, the reader has been misled. The missing question is: **how much code am I taking on when I call or change this?**

### Terms

| Term | Meaning |
|---|---|
| Own cost | The complexity of the function's own body |
| Reach | The functions in your module it can end up calling, each counted once |
| Reach cost | The own costs of everything in its reach, plus its own, added up |
| Cliff ratio | Reach cost divided by own cost |

This measures the **amount of code**, not running time. A cliff isn't necessarily slow, and slow code isn't necessarily a cliff. Use a profiler for speed.

### A Cliff Is Not Automatically Bad

Hiding complexity behind a simple call is what good abstraction does. `Save` may be exactly right as it is. A cliff only matters when the hidden part would **surprise** the caller: I/O, locking, retries, or global state behind a harmless-looking name. No tool can measure surprise directly, so the output has to be a short list for a person to judge, not a pass/fail check.

## The Value Proposition

If it works, it helps with:

- **Code review:** "this one-line change adds a call that brings in 70 functions."
- **Learning a codebase:** a short list of innocent-looking functions where the real work is hidden.
- **Changing code safely:** knowing what sits below a function before you edit or mock it.
- **Coding agents:** telling an agent that a short function needs more context before it is changed.

The strongest of these is probably code review. "What did this change newly pull in?" is more useful than a ranked list of an entire codebase, because someone is already looking at that code and deciding something.

### What Already Covers Part of This

- `callgraph` and `digraph`, from the Go team, can list what a function reaches, but don't rank or cost it.
- `gopls` shows call hierarchies one step at a time in an editor.
- `gograph` offers call graphs and complexity checks over MCP.

A brief search found no Go tool that ranks functions by hidden cost. That could mean there's a gap, or that nobody needs it. Look harder before building anything.

## What We Know So Far

These results come from throwaway prototypes run in December 2026. The Caddy version was commit `d9c996c`.

### The Old Implementation Doesn't Work

go-ast-wavelet matches calls by name, starting from `main`. In Caddy it reached **3** functions. In its own MCP server it reached **1**. Real programs register handlers and commands as values, and the walk never follows those. It also counted a shared helper once per path, which inflated totals.

### Type-Aware Call Graphs Fix Coverage

A prototype using Go's type-checked call graphs scored all **2,236** Caddy functions in under 10 seconds, starting from every function instead of just `main`. Coverage and speed aren't the problem.

### The Simple Ratio Mostly Finds Noise

| Caddy | Direct calls only | Including interface calls (VTA) |
|---|---|---|
| Functions with ratio ≥ 5 | 661 of 2,236 | 898 of 2,236 |
| Most functions reached by any one function | 142 | 1,636 |
| Top result | `parser.parseOne` | `AdminHandlerFunc.ServeHTTP` |

There are two separate problems:

- **Wrappers win.** Several top results are one-line functions that pass straight through to another. `Format` calls `FormatWithOptions`, and `parseHandle` calls `ParseSegmentAsSubroute`. The ratio is huge because the wrapper is tiny, and nobody is surprised.
- **Interface calls connect everything.** `ServeHTTP` could be any handler, so every handler appears to reach about 1,612 functions. The numbers are technically defensible and useless.

A ratio of 5 also flags 30% of the codebase, so a fixed threshold can't work.

## The Plan

Each step has a condition for stopping. Decide the result by these rules, not by how promising it feels.

### Step 1: Test the Idea by Hand

Write a throwaway script, not a tool. Use type-aware **direct calls only**, and change the ranking to deal with the noise:

1. Skip functions that only forward to one other function, and score the function they forward to instead.
2. Leave out `main`, `init`, and other entry points, where a large reach is expected.
3. Consider only functions with a small own cost, then rank those by **reach cost**, not by ratio.
4. Don't follow interface calls. Report how many were skipped, so the gap is visible.

Run it on Caddy, Prometheus, and one codebase you know well. Take the top 10 from each, and mix in 10 random functions of similar size from the same project. Shuffle them, hide the scores, and mark each one: "would this surprise someone calling it?"

**Continue only if** at least 5 of the top 10 are marked as surprising in at least two of the three projects, and the random functions do clearly worse. **Otherwise stop.** The idea was tested and didn't hold up.

### Step 2: Try It on Real Changes

Take 20 merged pull requests from one of those projects. For each, compare the reach of every changed function before and after.

**Continue only if** at least 3 of the 20 show something a reviewer would have wanted to know. If the ranked list passed Step 1 but this fails, there may still be a small exploration tool here, but not one people would run daily.

### Step 3: Build the Smallest Useful Tool

Only if both steps pass, start a new repository with one command:

```text
cliffs ./...               # ranked list of the module
cliffs -diff main ./...    # what this branch newly pulls in
```

The design should stay small:

- Use `go/packages`, `go/ssa`, and `callgraph/static` from `golang.org/x/tools`. Keep it on a recent release: v0.45.0 crashed on Caddy with Go 1.27, and v0.54.0 worked.
- Count each reached function once.
- For own cost, use an established measure such as cognitive complexity, not hand-picked weights.
- Explain every result by naming the most expensive functions underneath. A bare score isn't something a reader can act on.
- State the known gaps in the output: interface calls, function values, reflection, and code outside the module.

### What to Leave Out

- Wavelets, fingerprints, and any score that can't be explained in one sentence.
- Dead code and clone detection. Use `deadcode` and `dupl`.
- An MCP server, a dashboard, or a CI gate, until people are using the command.

## Open Questions

- Would counting surprising **effects** (I/O, locks, goroutines, global writes) below a call work better than counting code? It is closer to what "surprise" means, and may be the better idea.
- Should calls into dependencies count? Leaving them out hides real cost, and including them could swamp everything else.
- Is reach more useful as a ranking, or only as an answer when someone asks about a particular function?
