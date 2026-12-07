package lower

// closureCalls is what onlyCalledDirectly reads off a lowered program, in one walk of it: for each
// function, whether it is one the exemption may take, whether some node runs it outside any call's
// edges, how many times its closure value is used, and how many of those uses are accounted for as
// a direct call of it or its one binding.
type closureCalls struct {
	candidates map[int]bool
	escapes    map[int]bool
	uses       map[int]int
	accounted  map[int]int
}

// onlyCalledDirectly says that every call that can run function is an edge the graph collects, so its
// parameters' sources are its calls' arguments and nothing else (Lower's predicate on #qk8rztp S3c,
// scoped to the view proof by Compiler's ruling). It is #0d8s5ff's concern turned around: the
// MakeClosure arm marks a closure's parameters unknown because something the graph doesn't name might
// call it, and this answers yes only where nothing can, so the inversion #0d8s5ff owes isn't needed
// first. It holds for a function declared inside a function by name, nestedDeclarations' or a generic
// one's instance, that neither suspends nor takes a rest parameter, when:
//
//   - every MakeClosure of it, and every Read of the local its declaration binds it to, is the Closure
//     operand of a CallClosure whose ClosureTargets is exactly that function, never Unknown, with no
//     spread, not a bound closure's kept call and not optional;
//   - or is that binding's own Declare;
//   - every ClosureSelf in its body is the carrier of a CallClosure whose targets are bounded: its own
//     recursion, or a sibling's call through the group's shared cells, each an edge the graph
//     collects;
//   - the binding is written nowhere but its Declare;
//   - and nothing else names it as code to run: no BoundClosure, BoundMethod, method table, getter or
//     sort comparator.
//
// Any other node holding one of those values, an Effects or an argument among them, is a use not
// accounted for, so the answer is no and the parameters stay unknown, today's answer, which fails
// closed. An arrow or a function expression keeps today's answer too: a program arrow kept in a
// local stays a function value whose callers the proof doesn't see (iterable_views_test.go).
func (calls *closureCalls) onlyCalledDirectly(function int) bool {
	return calls.candidates[function] && !calls.escapes[function] && calls.uses[function] == calls.accounted[function]
}
