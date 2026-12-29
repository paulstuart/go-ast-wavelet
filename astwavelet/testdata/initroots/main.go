package main

var x = fromVar()

func fromVar() int { return 1 }

func init() { fromInit() }

func fromInit() {}

func main() { _ = x }
