# 99-wasm-crypto-import: the plant of its load test

The adapter makes sys.ts load node:crypto at module scope, so the built compiler loads crypto when it loads, and its
hash stores stop testing whether crypto loaded (#a63qc3y). `test.cjs` loads both compilers, stock TypeScript 6.0.3's
and the adapted tree's built one, each in a Node of its own: with node:crypto present both hash as Node's SHA-256
(TestCryptoHashesAsStock), and with it made absent stock falls back to djb2 while the adapted load stops
(TestCryptoAbsentStopsTheAdaptedLoad). stage3/lane/adapted_tree's TestWasmCryptoImportLoadsBothCompilers builds the
adapted tree's product and runs it.

The plant stores generateDjb2Hash as the Node host's createHash, where the adapter's own store is createSHA256Hash,
and moves getNodeSystem's `-after` text and its digest in `proofs/targets.json` to match, so the apply still passes.
The adapted compiler then loads and hashes with djb2, and TestCryptoHashesAsStock is red at its createHash. Verify's
Mutants step runs it as `stage3/adapt/99-wasm-crypto-import/test.mutants.md:1`; its run rebuilds the adapted
tree's product with the plant in it.

| Mutant    | Edit                                                                                                                | Patch                                                        | Red                                      | Run                                                                                                                                                                                                                     |
| --------- | ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------ | ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| djb2-hash | The adapter stores generateDjb2Hash as the Node host's createHash, with getNodeSystem's `-after` pin moved to match | `stage3/adapt/99-wasm-crypto-import/mutants/djb2-hash.patch` | `TestWasmCryptoImportLoadsBothCompilers` | `source cloud/sandboxed-job.sh && sandboxed_npm stage3/api stage3/typescript && sandboxed_typescript_source && go test -count=1 -timeout 0 -run '^TestWasmCryptoImportLoadsBothCompilers$' ./stage3/lane/adapted_tree/` |
