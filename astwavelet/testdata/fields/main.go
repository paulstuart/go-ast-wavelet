package main

type S struct{ Dir string }

// Dir shares its name with the field S.Dir but is never called.
func Dir() string { return "" }

func main() {
	s := S{}
	_ = s.Dir
}
