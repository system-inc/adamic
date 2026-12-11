package main

type scope struct {
	kind          string
	parent        *scope
	functionScope *scope
	loop          *scope
	start         int
	end           int
	names         map[string]*binding
}

// endAt closes the scope at end, the token just past its last, which is known only once the scope is parsed.
func (child *scope) endAt(end int) {
	child.end = end
}
