package main

import "github.com/paulstuart/go-ast-wavelet/astwavelet/testdata/multipkg/sub"

func main() {
	sub.F()
	local()
}

func local() {}

func deadLocal() {}
