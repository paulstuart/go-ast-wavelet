# Wavelets, From Scratch

This explains what this library does and how it works. You need to be comfortable reading code; the math is mostly adding, subtracting, and averaging. Each layer builds on the one before, so you can stop at any point and still have something true.

The project itself is retired: in testing, wavelets did no better than simpler methods at finding similar functions. The [README](README.md) has the results. The explanation below still holds, both for wavelets and for how the code works.

## The One-Paragraph Version

We turn source code into a list of numbers, one per line, where a bigger number means more is going on in that line. Then we look for patterns in those numbers at several zoom levels: a few lines, a function, a whole section. **A wavelet is the tool that asks "is something changing here, at this zoom level?"** Separately, we total up complexity through the call graph, to find functions that are expensive once you count everything they call.

## Layer 1: Code Becomes a List of Numbers

Wavelets work on numbers, so the first job is to get some.

Go's parser turns source into a tree (the AST), where each `if`, call, and variable name is a node. We give each kind of node a hand-picked weight:

| Node | Weight |
|------|--------|
| function declaration | 5.0 |
| `if`, `for`, `switch`, `select` | 4.0 |
| `range` loop, `go`, `defer` | 3.5 |
| assignment, function call | 1.0 |
| `return` | 0.8 |
| identifier | 0.1 |
| most other things | 0.5 |

A line's score is the sum of the weights of the nodes that start on it. For example, `if item > 0 {` scores 5.6:

```text
if statement 4.0 + comparison 0.5 + "item" 0.1 + "0" 0.5 + { block 0.5 = 5.6
```

Here is part of [samples/simple/main.go](samples/simple/main.go) with its real scores:

```text
 9.3  #########  func GnarlyFunction(items []int) {
 4.3  ####           for _, item := range items {
 5.6  ######             if item > 0 {
 4.6  #####                  switch item {
 1.0  #                      case 42:
 8.0  ########                   go func() {
 4.6  #####                          if true {
 2.7  ###                                fmt.Println("Deeply nested ...")
 0.0                                 }
 0.0                             }()
```

Turn your head sideways and it's a graph: line number along the bottom, busyness going up. That list of numbers is called a **signal**. Audio is the same thing, with loudness over time instead of busyness over lines.

The weights are judgment calls, not laws of nature. Scores are useful for comparing pieces of code with each other, but "5.6" means nothing by itself.

## Layer 2: Averages and Differences

This is the core idea. Take two numbers, 9 and 7. You can store them as they are, or as:

- their **average**: 8
- their **difference**: 2

Nothing is lost. Average plus half the difference gives 9, and average minus half the difference gives 7. But the information is now sorted into two kinds:

- The average says **what is generally going on here**: the blurry view.
- The difference says **what the blur hid**: the detail.

That is the **Haar wavelet**, the oldest and simplest wavelet. The code is the same idea in a loop ([haar.go](astwavelet/haar.go)):

```go
approx[i] = (a + b) / 2
detail[i] = a - b
```

"Approx" and "detail" are the standard names for the average and the difference.

## Layer 3: Repeat It to Zoom Out

Now the trick that makes it powerful: **do it again to the averages.** Suppose these are the scores of eight lines, with a busy patch at lines 5 and 6:

```text
lines:                1   1   1   1   9   7   1   1

2-line averages:        1       1       8       1
2-line differences:     0       0       2       0

4-line averages:            1              4.5
4-line differences:         0               7

8-line average:                   2.75
8-line difference:                -3.5
```

Read the differences from top to bottom:

- **2-line zoom:** the first two pairs are flat. Lines 5 and 6 differ slightly from each other (2).
- **4-line zoom:** lines 5-6 are very different from lines 7-8 (7).
- **8-line zoom:** the first half is quieter than the second half (-3.5; the minus sign just means the second half is bigger).

Each row answers "is something changing?" at a different size. That is what **multi-resolution** means. It works like an online map: zoomed in you see streets, zoomed out you see cities, and neither view replaces the other.

An ordinary metric gives you one number for the whole function. This tells you **where** things change and **at what size**.

### What Line Irregularity Measures

The library uses those differences to score individual lines. Each difference is shared equally among the lines it covers, ignoring its sign. For line 5 above:

```text
2/2 (2-line)  +  7/4 (4-line)  +  3.5/8 (8-line)  =  3.19
```

Line 1 gets 0 + 0 + 3.5/8 = 0.44. So line 5 ranks as a hotspot and line 1 doesn't. In plain words, **a high-irregularity line sits where the code's busyness changes sharply.**

## Layer 4: A Sliding Pattern Matcher

Haar has a limitation: it chops the file into fixed blocks (lines 1-2, 3-4, and so on). A busy patch that straddles two blocks gets different numbers from one that fits neatly inside a block.

The second wavelet fixes that by **sliding** along the file one line at a time. It is called the **Ricker**, or "Mexican hat", because of its shape:

```text
             __
            /  \
           /    \
  ________/      \________     <- zero
          \      /
```

More precisely, it is a positive bump in the middle with a shallow negative dip on each side:

| Distance from center | 0 | 1 | 2 | 3 | 4 |
|---|---|---|---|---|---|
| Weight | 1.000 | 0.000 | -0.406 | -0.089 | -0.005 |

To score a line, center the hat on it, multiply each nearby line's number by the hat's weight at that spot, and add it all up. In effect you are asking: **"is the middle busier than its surroundings?"**

- **A lump:** the middle is high and the sides are low, so the score is large and positive.
- **A quiet gap between busy areas:** the score is negative.
- **Flat code, whether all busy or all quiet:** the positives and negatives cancel, so the score is zero.

That cancellation is the defining feature of a wavelet: its weights add up to zero, so **it ignores steady levels and responds only to change**. The Haar difference does the same, since its weights are +1 and -1.

### Stretching the Hat

To zoom out, use a wider hat. The library uses widths of 1, 2, 4, 8, 16, 32, 64, and 128. In code this width is called the **scale**.

Here is a real run on a 400-line signal that is flat except for a one-line spike and a 16-line plateau. Each score is taken at the center of the feature:

| Hat width | Score at 1-line spike | Score at 16-line plateau |
|---|---|---|
| 1 | **8.00** | 0.00 |
| 2 | 5.66 | 0.02 |
| 4 | 4.00 | 4.35 |
| 8 | 2.83 | 13.69 |
| 16 | 2.00 | **14.11** |
| 32 | 1.41 | 10.96 |

The narrow hat finds the spike and can't see the plateau, because from the middle of a plateau everything looks flat. The wide hat finds the plateau. **The width that scores highest tells you roughly how big the feature is.**

The library picks out the high points and labels them by width: fine (1-2), medium (4-16), and coarse (32-128). When several widths find the same spot, it keeps the strongest.

### The Calculus Connection

You can skip this, but you have the background for it:

- The hat's formula is `(1 - t²) · e^(-t²/2)`. That is the bell curve `e^(-t²/2)` differentiated twice, with the sign flipped.
- A second derivative measures curvature. So this is "smooth the signal, then find where it curves over like a hilltop."
- "Weights add up to zero" is the statement that the hat's integral is zero.
- Sliding, multiplying, and summing is called **convolution**. It is an integral in the textbook and a `for` loop in [cwt.go](astwavelet/cwt.go).

### Two Names You Will See

- **DWT** (discrete wavelet transform) is the block-by-block method from Layer 3. It is fast and compact.
- **CWT** (continuous wavelet transform) is the sliding method from this layer. It is slower and more redundant, but more precise about location.

## Layer 5: Finding Functions With the Same Shape

If a function is a graph of busyness, two functions with similar graphs may be copies of each other. The library compares them like this:

1. Take the function's list of line scores.
2. Stretch or squeeze it to exactly 32 numbers, so that long and short functions can be compared.
3. Run the Haar steps from Layer 3 and keep only the differences, which gives 16 + 8 + 4 + 2 + 1 = 31 numbers. This is the function's **fingerprint**.
4. Scale the fingerprint to length 1, so that shape matters and overall size doesn't.
5. Multiply two fingerprints together, number by number, and add up the results.

Step 5 is **cosine similarity**. Think of each fingerprint as an arrow: 1 means both point the same way, 0 means they are unrelated, and negative means they tend to be opposites. Arrows with 31 dimensions can't be pictured, but the arithmetic is the same as in two.

For example, `SumPrices` and `CountBytes` below share no names, yet they score 1.000:

```go
func SumPrices(items []Item) int {     func CountBytes(files []File) int {
    total := 0                             n := 0
    for _, it := range items {             for _, f := range files {
        if it.OK {                             if f.Open {
            total += it.Price                      n += f.Size
        }                                      }
    }                                      }
    return total                           return n
}                                      }
```

Remember that this compares **rhythm, not meaning**. A high score says "go and look at these two", not "these are duplicates".

## Layer 6: The Call Graph

Everything so far looked at lines. This part looks at functions and what they call, and it is mostly plain tree arithmetic.

Each function gets a score for its own body. Then, from the bottom up:

- **Complexity** (`Approximation` in the code) is its own score plus the complexity of everything it calls.
- **Entropy** (`Detail` in the code) is how uneven its direct callees are, measured as a standard deviation.

From the sample program:

```text
main                 138.4  = 38.9 of its own + the four below
├── GnarlyFunction    39.1
├── Worker.Run        33.7  (includes Worker.process, 7.8)
├── util.Greet        18.5
└── SimpleFunction     8.2
```

`main` has an entropy of 12.24, because it calls both trivial and heavy functions. High entropy can mean a function mixes levels of abstraction, which makes it worth a look when refactoring.

### Is This Part Really a Wavelet?

Not strictly. It borrows the idea: one number summarizes the group, and another captures the differences within it. With exactly two callees, the standard deviation is half the difference between them, which is the Haar detail up to a factor of two. But it uses sums where Haar uses averages, and with more than two callees you can't rebuild the originals. "Wavelet-inspired" is the accurate description.

Also, "entropy" here just means unevenness. It isn't the entropy of physics or information theory.

### Results With No Wavelets at All

These come from walking the call graph:

- **Fan-in:** how many different functions call this one?
- **Complexity cliffs:** is the total far larger than the function's own body? If so, it looks cheap but isn't.
- **Dead code:** can this function be reached from `main`, either through calls or indirectly, such as by being passed around as a value?

## Which Question Uses Which Technique

| You want to know | Look at | Technique |
|---|---|---|
| Where does the code's texture change sharply? | Line irregularity | Haar, Layer 3 |
| Where are the dense lumps, and how big are they? | Structural boundaries | Ricker, Layer 4 |
| Which functions have the same shape? | Similar functions | Haar fingerprint, Layer 5 |
| What is expensive including its callees? | Complexity, cliffs | Tree sums, Layer 6 |
| What mixes simple and heavy work? | Entropy | Standard deviation, Layer 6 |
| What might I be able to delete? | Dead code | Graph walk, Layer 6 |

## Where to Be Skeptical

These are limits of the current implementation:

- **"Boundaries" are really centers.** The Ricker hat scores highest in the middle of a lump, not at its edge. Read a positive result as "there is a dense region around here" and a negative one as "there is a quiet gap around here", not as "cut the file on this line".
- **Coarse results need a long file.** The hat needs roughly 10 times its width in lines to fit: about 320 lines for width 32 and 1,280 for width 128. Past either end of the file, the code fills in with a mirror image of the lines it has. That keeps flat code scoring zero, but in a short file a wide hat is mostly looking at reflections, so expect few or no coarse results.
- **Haar depends on block alignment.** Adding one line at the top of a file can change the irregularity scores below it.
- **Shared functions are counted repeatedly.** A helper reached by three paths adds its complexity three times to the total at the top.
- **Calls are matched by name.** The library doesn't use type information, so two functions or methods with the same name can be confused. Treat "unreachable" as a lead and confirm it before deleting anything.
- **It sees structure, not correctness.** A busy line isn't a bad line. These numbers tell you where to look first.

## How to Explain It to Someone Else

> It scores every line of Go code by how much syntax is on it, which turns a file into a graph. Wavelets then find where that graph changes, at every zoom level from a couple of lines to whole sections. The same math gives each function a fingerprint, so we can spot ones with the same shape. Alongside that, it adds up complexity through the call graph to find functions that cost more than they appear to.

If they ask what a wavelet is:

> A small pattern of pluses and minuses that adds up to zero. Lay it over your data, multiply, and add. If the data is flat you get zero; if something changes there, you get a big number. Stretch the pattern to look for bigger changes.

## Glossary

| Term | Plain meaning |
|---|---|
| Signal | A list of numbers in order; here, one per source line |
| Wavelet | A small pattern that adds up to zero, used to detect change |
| Scale | How wide the pattern is stretched; the zoom level |
| Approximation | The average: the blurry view (in the call graph, a total) |
| Detail | The difference: what the blur hid (in the call graph, a standard deviation) |
| Coefficient | The score you get from laying the wavelet at one spot |
| Convolution | Slide, multiply, and add |
| Fingerprint | 31 numbers describing a function's shape |
| Cosine similarity | How closely two fingerprints point the same way |
