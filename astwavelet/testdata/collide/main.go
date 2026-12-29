// Package main imports two packages that are both named util and declare
// identically named functions and methods.
package main

import (
	autil "github.com/paulstuart/go-ast-wavelet/astwavelet/testdata/collide/a/util"
	butil "github.com/paulstuart/go-ast-wavelet/astwavelet/testdata/collide/b/util"
)

func main() {
	autil.Helper()
	_ = butil.Config{}.Validate()
}
