# Rest element wording mutants

Mutant run and restored through a Go overlay. Remove valueSlotKeeps' call to
restElementHeldOtherwise and its NotYet branch, leaving the keeping rule intact.
The overlay also removes the now-unused strconv import so the mutant compiles.

| Mutant                                                                       | File and line                          | Red test and assertion                                                                                                                                                                                                                      |
| ---------------------------------------------------------------------------- | -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Remove the rest-element diagnostic branch.                                   | `go/compiler/lower/expression.go:2188` | `TestRestElementWords/r12.a`, `/r12.ts`, `/r13.a`, `/r13.ts`, `/named-rest.a`, and `/named-rest.ts`, at `go/compiler/lower/rest_element_words_test.go:26`. Each receives the old weak sentence instead of the complete rest-element NotYet. |
| Print the rest element plus `[]` instead of the rest parameter's array type. | `go/compiler/lower/expression.go:2199` | `TestRestElementPrintedFixLowers/r12.a`, `/r12.ts`, `/r13.a`, and `/r13.ts`, at `go/compiler/lower/rest_element_words_test.go:78`. All four reject the extracted fix with TS2370 and TS2322.                                                |

The compiled mutant exited 1 for those four assertion failures. Its log is
`/workspace/scratch/2tnz278/mutant.log`. The first attempt only found the unused
import and did not count as the proof. Production source was never overlaid on
disk. The unmutated pin run passed, and the whole lower gate includes the pins.

After the wording correction, the removed-branch mutant was rerun in
`final-mutant.log`: all four message rows failed at line 25, and both printed-fix
rows failed at line 70 because the hint was absent. The array-spelling mutant
was run independently against the printed-fix check in `final-fix-mutant.log`.
Both compiled mutants exited 1 for these assertions. The pin file passed again
without either overlay. Gofmt and vet passed. The whole lower gate was not rerun
for the wording correction; its earlier run passed in 2211.755s.

With the view rest named from its own signature, both mutants were rerun.
`named-mutant.log` records six message rows red at line 26 and four extracted-fix
rows red at line 75. `named-fix-mutant.log` records all four extracted-fix rows
red at line 78, including r13 with its fixed head preserved. Both mutants exited
1; the unmutated pin file, gofmt and vet passed after restoration.
