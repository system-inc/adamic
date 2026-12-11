package fuzz

import "fmt"

// shareCut is one shared-slice scene: an owner of a known length, two slices that share it, and
// where the second is cut from the first instead of from the owner.
type shareCut struct {
	owner                  *Expression
	ownerUnits, ownerBytes int
	align                  int
	keptStart, keptEnd     int
	keptBytes              int
	pieceStart, pieceEnd   int
	pieceBytes             int
	nested                 bool
	// constant is an owner whose bytes are a program literal. A slice of one has no owner pointer
	// (the literal's reference count stays 0), so a further slice is judged against the outer slice,
	// not against the literal.
	constant bool
	needle   string
}

func (cut shareCut) check() {
	if cut.align < 1 || cut.ownerUnits < 1 || cut.owner == nil {
		// Invariant: allShareCuts builds every scene from an owner and a group of at least one unit.
		panic("fuzz: shared slice has no owner")
	}
	for _, bound := range []int{cut.keptStart, cut.keptEnd, cut.pieceStart, cut.pieceEnd} {
		if bound%cut.align != 0 {
			// Invariant: allShareCuts places every bound on a multiple of the group's width, so no cut splits a
			// code point.
			panic(fmt.Sprintf("fuzz: slice bound %d is not on a code point boundary of %d", bound, cut.align))
		}
	}
	if cut.keptStart < 0 ||
		cut.pieceStart < 0 ||
		cut.keptStart >= cut.keptEnd ||
		cut.pieceStart >= cut.pieceEnd ||
		cut.keptEnd > cut.ownerUnits ||
		cut.pieceEnd > cut.ownerUnits {
		// Invariant: allShareCuts takes every bound from inside the owner it built, each start before its end.
		panic("fuzz: shared slice bounds fall outside their owner")
	}
	mustShare(cut.keptBytes, cut.ownerBytes)
	if cut.nested {
		if cut.pieceStart < cut.keptStart ||
			cut.pieceEnd > cut.keptEnd ||
			(cut.pieceStart == cut.keptStart && cut.pieceEnd == cut.keptEnd) {
			// Invariant: allShareCuts cuts a nested scene's inner slice from strictly inside its outer one.
			panic("fuzz: inner slice is not a proper slice of the outer one")
		}
		if cut.constant {
			mustShare(cut.pieceBytes, cut.keptBytes)
		} else {
			mustShare(cut.pieceBytes, cut.ownerBytes)
		}
		return
	}
	mustShare(cut.pieceBytes, cut.ownerBytes)
}
