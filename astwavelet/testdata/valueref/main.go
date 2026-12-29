package main

import "net/http"

var table = map[string]func(){"x": fromVar}

func main() {
	http.HandleFunc("/", handle)
	_ = table
}

func handle(w http.ResponseWriter, r *http.Request) { helper() }

func helper() {}

func fromVar() {}

func unused() {}
