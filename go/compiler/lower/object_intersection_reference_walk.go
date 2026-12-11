package lower

// objectIntersectionReferenceWalk, set on a lowering only by a test, makes objectIntersection walk as it did
// before any answer was kept: with only the intersections being proven ended, so a test can hold every kept
// answer to that walk's. It's nil in production. Once it has walked budget intersections, every further one
// ends with objectIntersectionReferenceSpent, and the test reads the answer as no comparison made.
type objectIntersectionReferenceWalk struct {
	walks, budget int
}

// spent counts a reference walk and says whether its budget is spent.
func (walk *objectIntersectionReferenceWalk) spent() bool {
	walk.walks++
	return walk.walks > walk.budget
}
