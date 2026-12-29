package main

func Map[T any](xs []T, f func(T) T) []T {
	for i, x := range xs {
		xs[i] = f(x)
	}
	return xs
}

func double(x int) int { return 2 * x }

type Box[T any] struct{ v T }

func (b Box[T]) Get() T { return b.v }

func (b Box[T]) Unused() T { return b.v }

func main() {
	_ = Map([]int{1}, double)
	_ = Box[int]{}.Get()
}
