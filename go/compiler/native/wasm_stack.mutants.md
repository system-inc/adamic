# The wasm32 stack's placement, and its mutant

`WasiLinkFlags` (go/compiler/native_runtime/target.go) links every wasm32 module with `-Wl,--stack-first`, so the
128 KiB linear stack sits below the static data and a frame that runs past it reaches address 0 and traps out of
bounds, rather than writing over that data (documentation/wasm-limits.md, "The stack sits below the data").
`TestWasiStackOverflowTraps` (wasm_stack_test.go) holds it: a C program with a 512 KiB table of `0x5a5a5a5a` words
recurses 128 frames of 2 KiB without `ADAMIC_CHECK_STACK`, 256 KiB against the 128 KiB stack, linked with the
flags `WasiLinkFlags` gives a command and run under node:wasi by `go/compiler/native/wasm/run.mjs`. A shallow control
run of the same module, 8 frames deep, must print `checksum 198688218808320` and exit 0; the deep run must exit
nonzero, print no `checksum` line, and say "out of bounds" on stderr.

The edit is `go/compiler/native/mutants/wasm-stack-first-dropped.patch`, the flag line alone, applied to a copy of the
tree by the mutants-red gate. With it applied, the deep run prints a `checksum` below 198688218808320 and leaves
through `_Exit(0)`; run.mjs then finds its canary at `__stack_low` overwritten and exits 1 with its AssertionError,
and stderr holds no "out of bounds", so the test goes red on "an unchecked overflow past the stack". A run that hangs
instead fails at observeWASI's 30 s deadline. The shallow control stays green. Measured on Loom (J-6fvzff5, at
c6efebac): with the patch applied the deep run printed `checksum 148397688815760` and run.mjs failed "the reserved
linear-stack margin was overwritten", exit 1, so the test went red; without it the test passed, and the wasm32 oracle
held 4,150 passing tests both ways with none moved.

| Mutant                                                                      | Patch                                                       | Red                          | Run                                                                                                                                                                            |
| --------------------------------------------------------------------------- | ----------------------------------------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| The stack back above the data: `--stack-first` dropped from `WasiLinkFlags` | `go/compiler/native/mutants/wasm-stack-first-dropped.patch` | `TestWasiStackOverflowTraps` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && ADAMIC_TEST_WASI=1 go test ./go/compiler/native/ -count=1 -run '^TestWasiStackOverflowTraps$'` |
