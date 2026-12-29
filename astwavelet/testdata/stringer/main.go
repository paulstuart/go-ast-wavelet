package main

import "fmt"

type T struct{}

// String is called by fmt through fmt.Stringer, which has no AST here.
func (T) String() string { return "t" }

// Name satisfies nothing and is called by nothing.
func (T) Name() string { return "t" }

func main() { fmt.Println(T{}) }
