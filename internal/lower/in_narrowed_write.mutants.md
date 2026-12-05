# Mutants for a write an in test's Record member alone takes (#yqbg9vz, ruled Nov 11)

Each is one edit, run on a house box, then put back. The pins are TestInNarrowedWritesArePinned.

| Mutant           | Edit                                                                                              | Red                                                                                                                                                   |
| ---------------- | ------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| The stop dropped | in_narrowed_write.go, `inNarrowedWriteGap`: `if !ast.IsAssignmentTarget(node) {` made `if true {` | every write pin, i3, i4 and w1 to w5 in .a and .ts, lowers; i3 faults under the sanitizers or prints other than Node's text1, which its failure shows |
