# Mutants for readBinaryFile (#x8c2vn1)

`TestInputAgreesWithNode` (input_test.go) holds `testdata/read_binary_files.a` to Node on release native, sanitized
native and the JavaScript backend. It reads a file of every byte value 0 to 255, an empty file, one of 20,000 bytes (length and checksum only) and a file that is no
UTF-8, and prints each one's length, its bytes joined by spaces and a checksum, then each failure's message: a missing
file, a directory, an empty path, a path through a file and a path holding a NUL.

**M1, the native read drops the file's last byte.** `adamic_read_binary_file` (`go/compiler/native_runtime/c/input.c`)
takes one off the length after the read, so the typed array is one byte short. The C compiles and runs clean under both
sanitizers, and the fixture's length line, byte line and checksum differ from Node's on every non-empty file. Red at
`TestInputAgreesWithNode/internal/oracle/testdata/read_binary_files.a`, "stdout differs".

**M2, the native read answers a missing file as a permission failure.** The same function hands `failure` EACCES where
the read stopped on ENOENT, so a missing path, and an empty one, say `permission denied` where Node's words are
`no such file`. A directory, a path through a file and a path with a NUL are unmoved. Red at the same test.

**M3, the oracle's own read drops the file's last byte.** `readBinaryFile` in `go/tests/oracle/node/adamic.mjs` makes its
`Uint8Array` one byte short, which Node and the JavaScript backend both run, so native, which reads every byte, is the
one that disagrees. Red at the same test.

**M4, the oracle's own read shares Node's buffer pool.** `readBinaryFile` in `go/tests/oracle/node/adamic.mjs` builds its
`Uint8Array` over the Buffer `readFileSync` returned, `new Uint8Array(buffer.buffer, buffer.byteOffset,
buffer.byteLength)`, so for a small file its buffer is the pool's 8 KiB and its byteOffset isn't zero. Every byte a
program reads is right, so `read_binary_files.a` stays green; `TestReadBinaryFileIsAnExactArray` runs the oracle's
runtime on a 3 byte file and a 5,000 byte one and goes red at the small file's row.

Each row below is in the machine form verify's Mutants step runs by its name,
`go/tests/oracle/read_binary_files.mutants.md:<row>`: its patch is the planted text above, applied at the head, and
its Red test goes red.

| Mutant                                               | Patch                                                                           | Red                                                                    | Run                                                                                                                                                                                                                                                                |
| ---------------------------------------------------- | ------------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| M1, the native read drops the file's last byte       | `go/tests/oracle/mutants/read-binary-files/native-drops-last-byte.patch`        | `TestInputAgreesWithNode/internal/oracle/testdata/read_binary_files.a` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle/ -count=1 -timeout 0 -run '^TestInputAgreesWithNode$'` |
| M2, the native read answers a missing file as denied | `go/tests/oracle/mutants/read-binary-files/native-missing-file-is-denied.patch` | `TestInputAgreesWithNode/internal/oracle/testdata/read_binary_files.a` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle/ -count=1 -timeout 0 -run '^TestInputAgreesWithNode$'` |
| M3, the oracle's own read drops the file's last byte | `go/tests/oracle/mutants/read-binary-files/oracle-drops-last-byte.patch`        | `TestInputAgreesWithNode/internal/oracle/testdata/read_binary_files.a` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle/ -count=1 -timeout 0 -run '^TestInputAgreesWithNode$'` |
| M4, the oracle's own read shares Node's buffer pool  | `go/tests/oracle/mutants/read-binary-files/oracle-shares-the-pool.patch`        | `TestReadBinaryFileIsAnExactArray`                                     | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -timeout 0 -run '^TestReadBinaryFileIsAnExactArray$'`               |
