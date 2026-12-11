package lower

// containerFitWalk is one containerWhereOtherGoes walk's state. busy is each pair in progress by its
// stack index; done is each pair judged in this walk; frame is the running pair's taint and leans,
// gathered from what it reached; held is each done fit still leaning on a pair in progress, waiting for
// that pair to finish; pastDepth counts the pairs judged past containerFitDepth; values and targets
// count, for each side, the generics growing deeper on the path of pairs in progress.
type containerFitWalk struct {
	busy      map[containerFitPair]int
	done      map[containerFitPair]containerFitAnswer
	frame     containerFitAnswer
	held      []containerFitPair
	pastDepth int
	values    typeNesting
	targets   typeNesting
}

// absorb gathers what a reached pair's answer rests on into the running pair's.
func (walk *containerFitWalk) absorb(answer containerFitAnswer) {
	walk.frame.tainted = walk.frame.tainted || answer.tainted
	walk.frame.leans = min(walk.frame.leans, answer.leans)
}

// settle decides, as the pair at stack index finishes with answer, every fit held since it started
// (walk.held[heldFrom:]), all of which were judged inside it. If it stops, each is forgotten, since any
// of them may have assumed it fits; if its answer is tainted, so is each. Otherwise each that leaned on
// it now leans on what it leaned on, and is kept once that's nothing.
func (walk *containerFitWalk) settle(lowering *lowering, index int, heldFrom int, answer containerFitAnswer) {
	held := walk.held[:heldFrom]
	for _, pair := range walk.held[heldFrom:] {
		fit := walk.done[pair]
		switch {
		case answer.stop != "":
			delete(walk.done, pair)
			continue
		case answer.tainted:
			fit.tainted, fit.leans = true, containerFitNoLean
		case fit.leans >= index:
			fit.leans = answer.leans
		default:
			fit.leans = min(fit.leans, answer.leans)
		}
		walk.done[pair] = fit
		if fit.tainted {
			continue
		}
		if fit.leans == containerFitNoLean {
			lowering.containerFits[pair] = fit.stop
			continue
		}
		held = append(held, pair)
	}
	walk.held = held
}
