package lower

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// objectIntersectionChain is a program whose types are a chain of plain shapes, each level's two fields
// holding the next level intersected with one of two plain shapes. The intersections a walk meets number
// two a level, but the paths to them double at each one, so a walk that settles nothing proves 2^levels
// fields (#vp9f4yd, tsc's jsDocCache census, which stalled at 1,860 of 4,064 units).
func objectIntersectionChain(levels int) string {
	var source strings.Builder
	source.WriteString("interface P { readonly p: number; }\ninterface Q { readonly q: string; }\n")
	for level := 0; level < levels; level++ {
		fmt.Fprintf(
			&source,
			"interface L%d { readonly a?: L%d & P; readonly b?: L%d & Q; readonly n: number; }\n",
			level,
			level+1,
			level+1,
		)
	}
	fmt.Fprintf(&source, "interface L%d { readonly n: number; }\n", levels)
	source.WriteString("function count(x: L0 & P): number { return x.n + x.p; }\n")
	source.WriteString("console.log(String(count({ n: 1, p: 2 })));\n")
	return source.String()
}

// An intersection reached by many paths is proven once: objectIntersection keeps each settled answer, so a
// chain whose paths double at every level lowers within the test's budget (#vp9f4yd). The lowering is waited on
// until it returns or test_deadline's teardown comes before go test's alarm, so one that runs on is this test's
// red. Its context stays its own: a lowering ended by the teardown would return an error this test only logs.
// Mutant: the kept answer never read, and the 40-level row runs until the teardown.
func TestObjectIntersectionSettlesEachIntersectionOnce(test *testing.T) {
	test.Parallel()
	for _, levels := range []int{4, 40} {
		test.Run(fmt.Sprintf("levels_%d", levels), func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load(
				[]string{writeAgreementSource(test, "main.ts", objectIntersectionChain(levels))},
			)
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			done := make(chan error, 1)
			go func() {
				_, lowerError := Lower(context.Background(), program)
				done <- lowerError
			}()
			select {
			case lowerError := <-done:
				test.Logf("%d levels: %v", levels, lowerError)
			case <-test_deadline.Context(test).Done():
				test.Fatalf("%d levels: lowering still running at the test's deadline", levels)
			}
		})
	}
}
