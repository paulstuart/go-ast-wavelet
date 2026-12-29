package main

func main() { A() }

func A() {
	B()
	C()
}

func B() { D() }

func C() { D() }

func D() {
	for i := 0; i < 3; i++ {
		if i > 1 {
			E()
		}
	}
}

// E and F are mutually recursive.
func E() { F() }

func F() { E() }
