package main

type Shape interface{ Area() float64 }

type Square struct{}

func (Square) Area() float64 { return 1 }

type Circle struct{}

// Area on the pointer receiver: *Circle implements Shape.
func (*Circle) Area() float64 { return 3 }

type Rock struct{}

// Area has the right name but the wrong signature: Rock is not a Shape.
func (Rock) Area() int { return 0 }

func main() {
	var s Shape = Square{}
	_ = s.Area()
}
