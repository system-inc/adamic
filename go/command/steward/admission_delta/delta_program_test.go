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

// A memory error is said as that even where nothing could be compared, so the line says what the red says. Mutant
// (memory-error.mutants.md, void-said-first): the void asked first, so it reads as not judged.
func TestAdmissionDeltaSaysAMemoryErrorBeforeAVoid(test *testing.T) {
	test.Parallel()
	program := deltaProgram{Class: "newly-accepted", Sampled: true, VoidReason: "node timeout", MemoryUnsafe: true}
	if said := program.judgment(); said != "a memory error in its native run" {
		test.Fatalf("judgment %q", said)
	}
}

// A program the delta failed for never finishing where Node did is charged with both times, not as a wrong answer.
// Mutant (hang.mutants.md): the field unread, so it reads as disagreeing with Node.
func TestAdmissionDeltaNamesAHang(test *testing.T) {
	test.Parallel()
	agree := false
	const hung = "native didn't finish in 3m0s alone, where Node took 0.4 s"
	program := deltaProgram{Class: "newly-accepted", Sampled: true, Agree: &agree, Hung: hung}
	if said := program.judgment(); said != hung {
		test.Fatalf("judgment %q", said)
	}
	if !program.disagrees() {
		test.Fatal("a hang is no charge against the change")
	}
}
