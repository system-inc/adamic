# The runtime imports no compiler package: a mutant (#tb722h2 H2)

The mutant is one edit, applied alone, then reverted. Run
`go test ./compiler/native_runtime/compiler_free -run '^TestTheRuntimeImportsNoCompilerPackage$' -count=1 -v`.
Not run yet: written on a machine that doesn't build Go, so "goes red" below is what the code says, not what a run
printed.

## M1. A blank import of compiler/ir in the runtime

File: compiler/native_runtime/options.go, its import.

Old:

```go
import "os"
```

New:

```go
import (
	"os"

	_ "github.com/system-inc/adamic/compiler/ir"
)
```

Expected: TestTheRuntimeImportsNoCompilerPackage goes red with `compiler/native_runtime imports the compiler, so every
compiler edit moves every runtime archive's key: github.com/system-inc/adamic/compiler/ir`, followed by any other
package of compilerPackages, or under one, that compiler/ir imports in turn.
