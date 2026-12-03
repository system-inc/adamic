# The wasm32 RegExp runner tests skip with their product: mutants

TestRegExpRunnerMetadataWASI and TestRegExpRunnerUtilitiesWASI read the wasm runtime archive TestProduct_RegExpRunnerWASI settles, and that product skips unless `ADAMIC_ORACLE_WASI=1` (runtimeproducts' skipUnlessSet). So regExpRunnerWasiShard skips by the same setting, through `wasitest.Require(test, runtimeproducts.OracleWASI)` (#8me201p). The mutant drops the skip, keeping both imports read so the package still compiles; the run settles the package's products without the setting, as touched-packages-whole does, so the wasm product skips and the test looks its archive up and fails "not built ahead", the red of J-1eewjth.

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| require-dropped | regExpRunnerWasiShard no longer skips without ADAMIC_ORACLE_WASI=1, so it runs where its product skipped. | `cmd/adamic-test262/mutants/regexp-wasi/require-dropped.patch` | `TestRegExpRunnerMetadataWASI` | `source cloud/sandboxed-job.sh && sandboxed_products ./cmd/adamic-test262/ && go test -count=1 -run '^TestRegExpRunnerMetadataWASI$' ./cmd/adamic-test262/` |
