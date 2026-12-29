package astwavelet

import (
	"fmt"
	"math"
	"testing"
)

// A wavelet sums to zero, so a flat signal must score zero at every scale,
// including scales whose kernel is far wider than the signal.
func TestComputeCWTFlatSignalScoresZero(t *testing.T) {
	for _, n := range []int{1, 2, 10, 76, 400} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			signal := make([]float64, n)
			for i := range signal {
				signal[i] = 1
			}
			cwt := ComputeCWT(signal, DefaultScales)
			for si, scale := range cwt.Scales {
				for i, c := range cwt.Coefficients[si] {
					if math.Abs(c) > 0.01 {
						t.Errorf("scale %v: coefficient at line %d = %.4f, want 0", scale, i+1, c)
						break
					}
				}
			}
		})
	}
}
