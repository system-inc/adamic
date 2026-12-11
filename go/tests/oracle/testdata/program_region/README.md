# Program region's parser workload

`parser/` and `scanner/` are a frozen copy of the typescript-go scanner and parser written in Adamic, taken byte for byte
from adamic 7cd9a8fb's `stage1/typescript`. They are only this oracle's workload: `parse.a` and `context.a` parse tsc's
own source (`parse_manifest.json` pins it) inside a program region, and `go/progress/drivers/parser/witness.a` and
go/compiler/native's closure convention test read the same copy. Nothing here is the port, which lives in cohere's own
repository under `adamic/`. The copy is never edited except to follow the compiler, so a change in what the oracle
measures is a change in the compiler, not in its workload.

Each directory keeps its `LICENSE` (Apache 2.0) and `NOTICE`, since the code is Microsoft's, ported.
