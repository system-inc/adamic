# The runtime imports no compiler package: a mutant (#tb722h2 H2)

The mutant is one edit, applied alone, then reverted. Run
`go test ./go/compiler/native_runtime/compiler_free -run '^TestTheRuntimeImportsNoCompilerPackage$' -count=1 -v`.
Not run yet: written on a machine that doesn't build Go, so "goes red" below is what the code says, not what a run
printed.

## M1. A blank import of go/compiler/ir in the runtime

File: go/compiler/native_runtime/options.go, its import.

Old:

```go
import "os"
```

New:

```go
import (
	"os"

	_ "github.com/system-inc/adamic/go/compiler/ir"
)
```

Expected: TestTheRuntimeImportsNoCompilerPackage goes red with `go/compiler/native_runtime imports the compiler, so every
compiler edit moves every runtime archive's key: github.com/system-inc/adamic/go/compiler/ir`, followed by any other
package of compilerPackages, or under one, that go/compiler/ir imports in turn.
