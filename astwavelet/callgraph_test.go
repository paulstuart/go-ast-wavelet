package astwavelet

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// analyzeModule writes files as a throwaway module and analyzes its root package.
func analyzeModule(t *testing.T, files map[string]string) *Report {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/t\n\ngo 1.24\n"
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := Analyze(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func names(refs []FuncRef) []string {
	var out []string
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func TestFanInCountsDistinctCallers(t *testing.T) {
	report := analyzeModule(t, map[string]string{"main.go": `package main

func helper() {}
func shared() { helper() }
func a()      { shared() }
func b()      { shared() }
func main()   { a(); b() }
`})
	for name, want := range map[string]int{"shared": 2, "helper": 1, "a": 1} {
		if got := report.FanIn[name]; got != want {
			t.Errorf("FanIn[%q] = %d, want %d", name, got, want)
		}
	}
}

func TestDeadCodeClassification(t *testing.T) {
	report := analyzeModule(t, map[string]string{"main.go": `package main

var table = map[string]func(){"x": fromVar}

func fromVar()      {}
func callback()     { viaCallback() }
func viaCallback()  { nested(alsoValue) }
func nested(func()) {}
func alsoValue()    {}
func fromInit()     {}
func init()         { fromInit() }
func dead()         { onlyFromDead() }
func onlyFromDead() {}
func run(f func())  { f() }
func main()         { run(callback) }
`})
	if got, want := names(report.DeadCode.Called), []string{"main", "run"}; !slices.Equal(got, want) {
		t.Errorf("Called = %v, want %v", got, want)
	}
	want := []string{"alsoValue", "callback", "fromInit", "fromVar", "init", "nested", "viaCallback"}
	if got := names(report.DeadCode.Referenced); !slices.Equal(got, want) {
		t.Errorf("Referenced = %v, want %v", got, want)
	}
	if got, want := names(report.DeadCode.Unreachable), []string{"dead", "onlyFromDead"}; !slices.Equal(got, want) {
		t.Errorf("Unreachable = %v, want %v", got, want)
	}
}

// Imported functions are indexed under two keys but are one function.
func TestDeadCodeListsImportedFunctionOnce(t *testing.T) {
	report := analyzeModule(t, map[string]string{
		"main.go":      "package main\n\nimport \"example.com/t/util\"\n\nfunc main() { util.Greet() }\n",
		"util/util.go": "package util\n\nfunc Greet() {}\n",
	})
	if got, want := names(report.DeadCode.Called), []string{"main", "util.Greet"}; !slices.Equal(got, want) {
		t.Errorf("Called = %v, want %v", got, want)
	}
	if got := names(report.DeadCode.Unreachable); len(got) != 0 {
		t.Errorf("Unreachable = %v, want none", got)
	}
}
