package astwavelet

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The sample spans two files, so any line numbering that runs on from one file
// into the next points past the end of a file or at the wrong one.
func TestAnalyzeReportsLinesWithinTheirFile(t *testing.T) {
	report, err := Analyze("../samples/simple", "main")
	if err != nil {
		t.Fatal(err)
	}

	filesSeen := make(map[string]bool)
	check := func(kind, file string, line int) {
		t.Helper()
		src, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s at line %d: %v", kind, line, err)
			return
		}
		if n := bytes.Count(src, []byte("\n")) + 1; line < 1 || line > n {
			t.Errorf("%s at %s:%d, but the file has %d lines", kind, file, line, n)
		}
		filesSeen[filepath.Base(file)] = true
	}
	for _, b := range report.Boundaries {
		check("boundary", b.File, b.Line)
	}
	for _, h := range report.LineHotspots {
		check("hotspot", h.File, h.Line)
	}

	for _, want := range []string{"main.go", "util.go"} {
		if !filesSeen[want] {
			t.Errorf("no results reported for %s", want)
		}
	}
}
