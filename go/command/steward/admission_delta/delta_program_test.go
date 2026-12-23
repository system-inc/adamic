package admission_delta

import "testing"

// A program the delta failed for a memory error is charged as that, though it agrees with Node: without this the step
// failed naming no program. Mutant (memory-error.mutants.md): the field unread, so it reads as agreeing.
func TestAdmissionDeltaNamesAMemoryError(test *testing.T) {
	test.Parallel()
	agree := true
	program := deltaProgram{Class: "newly-accepted", Sampled: true, Agree: &agree, MemoryUnsafe: true}
	if said := program.judgment(); said != "a memory error in its native run" {
		test.Fatalf("judgment %q", said)
	}
	if program.disagrees() {
		test.Fatal("a memory error is charged twice")
	}
}
