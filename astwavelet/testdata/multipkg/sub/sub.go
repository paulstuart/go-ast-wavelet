package sub

// F is called from main under the qualified name sub.F.
func F() { g() }

func g() {}

// Dead is never called.
func Dead() {}
