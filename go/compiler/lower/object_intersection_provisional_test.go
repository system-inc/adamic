package lower

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// objectIntersectionWrapped is tsc's WrappedExpression<T> cut down (types.ts): arms outer expressions, each
// holding an expression, and Wrapped<T>, each of them intersected with a field that holds Wrapped<T> again, or
// T. Leaf is T, with leaf among its fields, and tail follows the declarations. Every arm's expression field holds
// the union of every arm, Expression & Outer<n> & { readonly expression: Wrapped<Leaf> } for each n, and
// Expression & Leaf, so a walk proving one arm meets each other one inside it (#abmdp8b).
func objectIntersectionWrapped(arms int, leaf, tail string) string {
	var source strings.Builder
	source.WriteString("interface Expression { readonly kind: number; readonly pos: number; }\n")
	outer := make([]string, 0, arms)
	for arm := range arms {
		fmt.Fprintf(
			&source,
			"interface Outer%d extends Expression { readonly kind: %d; readonly expression: Expression; readonly note%d: string; }\n",
			arm,
			arm,
			arm,
		)
		outer = append(outer, fmt.Sprintf("Outer%d", arm))
	}
	fmt.Fprintf(&source, "type OuterExpression = %s;\n", strings.Join(outer, " | "))
	fmt.Fprintf(
		&source,
		"interface Leaf extends Expression { readonly kind: %d; %s readonly text: string; }\n",
		arms,
		leaf,
	)
	source.WriteString(
		"type Wrapped<T extends Expression> = OuterExpression & { readonly expression: Wrapped<T>; } | T;\n",
	)
	source.WriteString(tail)
	return source.String()
}

// objectIntersectionWrappedOptional is the field Leaf holds as tsc's ArrowFunction.name is retyped (#py82sgy cause
// 1), so every arm holds, and objectIntersectionWrappedNever the field as tsc declares it, which no value has.
const (
	objectIntersectionWrappedOptional = "readonly name?: undefined;"
	objectIntersectionWrappedNever    = "readonly name: never;"
	objectIntersectionWrappedProbe    = "function probe(value: Wrapped<Leaf>): void {}\n"
)

// objectIntersectionWrappedProgram reads a Wrapped<Leaf> of arms arms, made as a Leaf.
func objectIntersectionWrappedProgram(arms int) string {
	return objectIntersectionWrapped(arms, objectIntersectionWrappedOptional, fmt.Sprintf(
		"function depth(value: Wrapped<Leaf>): number { return value.kind; }\nconsole.log(String(depth({ kind: %d, pos: 0, text: 'leaf' })));\n",
		arms,
	))
}

// The representation of Wrapped<Leaf> takes walks linear in its arms, where it took every order of them: each
// arm's walk leans on the arm above it, and kept no success, so the walk crossed every arm again inside each one
// (#abmdp8b, tsc's namedEvaluation.ts past 25 minutes with ArrowFunction.name retyped, J-eyfdhrk). The walks are
// objectIntersectionSteps' count, one for each intersection whose fields are walked, counted, not timed. The
// representation is asserted exactly: every arm and Leaf are objects, so the union is one. Mutant: no success
// made provisional (main's objectIntersection), and the walks at 8 arms are hundreds of times those at 4.
//
// Not parallel: objectIntersectionSteps counts every lowering in the package while it's set, and no parallel test
// runs beside a sequential one.
func TestObjectIntersectionWrappedTakesLinearSteps(test *testing.T) {
	var steps atomic.Int64
	objectIntersectionSteps.Store(&steps)
	test.Cleanup(func() { objectIntersectionSteps.Store(nil) })
	measure := func(arms int) int64 {
		lowering, node := representationReasonParameter(
			test,
			objectIntersectionWrapped(arms, objectIntersectionWrappedOptional, objectIntersectionWrappedProbe),
		)
		proven := lowering.checker.GetTypeAtLocation(node)
		steps.Store(0)
		if of, known, reason := lowering.representationReason(proven); of != ir.Object || !known || reason != "" {
			test.Fatalf(
				"%d arms: representationReason(%s) = (%v, %t, %q), want (%v, true, \"\")",
				arms,
				lowering.checker.TypeToString(proven),
				of,
				known,
				reason,
				ir.Object,
			)
		}
		return steps.Load()
	}
	walks := make([]string, 0, 8)
	for arms := 1; arms <= 8; arms++ {
		walks = append(walks, fmt.Sprintf("%d arms %d", arms, measure(arms)))
	}
	test.Logf("walks: %s", strings.Join(walks, ", "))
	const arms = 4
	small, large := measure(arms), measure(2*arms)
	// Each arm is two intersections, the arm itself and the arm as its expression field holds it.
	if small < 2*arms {
		test.Fatalf(
			"%d walks at %d arms, fewer than each arm's two intersections: not the shape this program was written to make",
			small,
			arms,
		)
	}
	if 2*large > 5*small {
		test.Fatalf("%d walks at %d arms and %d at %d: not linear", small, arms, large, 2*arms)
	}
}

// A program reading tsc's nine-armed shape lowers within the test's budget (#abmdp8b). The lowering is waited on until
// it returns or test_deadline's teardown comes before go test's alarm, so one that runs on is this test's red. Its
// context stays its own: a lowering ended by the teardown would return an error this test only logs.
func TestObjectIntersectionWrappedLowersInTime(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load(
		[]string{writeAgreementSource(test, "main.ts", objectIntersectionWrappedProgram(9))},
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
		test.Logf("9 arms: %v", lowerError)
	case <-test_deadline.Context(test).Done():
		test.Fatal("9 arms: lowering still running at the test's deadline")
	}
}

// objectIntersectionReferenceBudget is how many intersections a reference walk may walk before its comparison is
// given up, since the walk with no kept answer is the exponential one.
const objectIntersectionReferenceBudget = 200000

// objectIntersectionComparison holds every answer objectIntersection gives a caller to the reference walk's, from
// the same lowering as it stood, and counts the answers compared and those whose reference walk ran out.
type objectIntersectionComparison struct {
	compared, spent atomic.Int64
}

// install shows the comparison every answer, until t ends. A difference panics, which the lowering's caller
// reports.
func (comparison *objectIntersectionComparison) install(test *testing.T) {
	test.Helper()
	compare := func(lowering *lowering, proven *checker.Type, kept objectIntersectionVerdict) {
		// What's provisional rests on a walk in progress, and none is.
		if len(lowering.objectIntersectionPending) != 0 || len(lowering.objectIntersectionProvisional) != 0 {
			panic(fmt.Sprintf(
				"objectIntersection (#abmdp8b): %d answers pending and %d provisional with no intersection being proven",
				len(lowering.objectIntersectionPending),
				len(lowering.objectIntersectionProvisional),
			))
		}
		low := lowering.objectIntersectionLow
		reference := &objectIntersectionReferenceWalk{budget: objectIntersectionReferenceBudget}
		lowering.objectIntersectionReference = reference
		held, known, reason := lowering.objectIntersection(proven)
		lowering.objectIntersectionReference = nil
		lowering.objectIntersectionLow = low
		if reference.walks > reference.budget {
			comparison.spent.Add(1)
			return
		}
		comparison.compared.Add(1)
		if walked := (objectIntersectionVerdict{held: held, known: known, reason: reason}); walked != kept {
			panic(fmt.Sprintf(
				"objectIntersection (#abmdp8b) answered %s (%v, %t, %q), the reference walk (%v, %t, %q)",
				lowering.checker.TypeToString(proven),
				kept.held,
				kept.known,
				kept.reason,
				held,
				known,
				reason,
			))
		}
	}
	objectIntersectionCompared.Store(&compare)
	test.Cleanup(func() { objectIntersectionCompared.Store(nil) })
}

// lower lowers loaded with the comparison installed. Whether the program lowers is beside the point; a panic, a
// difference the comparison found, fails t.
func (comparison *objectIntersectionComparison) lower(test *testing.T, path string, loaded *load.Program) {
	test.Helper()
	defer func() {
		if failure := recover(); failure != nil {
			test.Fatalf("%s: %v", path, failure)
		}
	}()
	// Ignored: whether the program lowers is beside the point; a difference the comparison finds panics, and the
	// recover above fails test with it.
	Lower(context.Background(), loaded)
}

// objectIntersectionProgramShape is a source that may make an intersection: a type joined by &.
var objectIntersectionProgramShape = regexp.MustCompile(`[A-Za-z0-9_>})\]]\s*&\s*[A-Za-z_{(\[]`)

// Every answer objectIntersection gives a caller is the reference walk's, the walk with no kept answer, from the
// same lowering: on the Wrapped<Leaf> shape, whose arms all hold and whose arms all stop at Leaf's never field,
// asked directly and lowered; on #vp9f4yd's chain; and lowering every program of go/tests/oracle's corpus whose
// source joins a type by &. The memo changes what a walk costs, never what it answers.
//
// Not parallel: objectIntersectionCompared changes every lowering in the package while it's set, and no parallel
// test runs beside a sequential one. The corpus's subtests are parallel with one another, and the comparison goes
// off only once they're done.
func TestObjectIntersectionKeepsTheReferenceWalksAnswers(test *testing.T) {
	comparison := &objectIntersectionComparison{}
	comparison.install(test)
	for _, row := range []struct {
		name, leaf string
		known      bool
	}{
		{"optional", objectIntersectionWrappedOptional, true},
		{"never", objectIntersectionWrappedNever, false},
	} {
		// Not parallel: each row reads comparison.compared before and after its own answer, a count a sibling
		// running beside it would move.
		test.Run("wrapped_"+row.name, func(test *testing.T) {
			before := comparison.compared.Load()
			lowering, node := representationReasonParameter(
				test,
				objectIntersectionWrapped(4, row.leaf, objectIntersectionWrappedProbe),
			)
			proven := lowering.checker.GetTypeAtLocation(node)
			func() {
				defer func() {
					if failure := recover(); failure != nil {
						test.Fatal(failure)
					}
				}()
				_, known, reason := lowering.representationReason(proven)
				if known != row.known || !row.known && !strings.Contains(reason, "never (no value has it)") {
					test.Fatalf(
						"representationReason(%s) = (%t, %q), want known %t",
						lowering.checker.TypeToString(proven),
						known,
						reason,
						row.known,
					)
				}
			}()
			if comparison.compared.Load() == before {
				test.Fatal("no answer compared")
			}
		})
	}
	for _, row := range []struct{ name, source string }{
		{"wrapped_lowered", objectIntersectionWrappedProgram(4)},
		{"chain", objectIntersectionChain(4)},
	} {
		// Not parallel: each row reads comparison.compared before and after its own lowering, a count a sibling
		// running beside it would move.
		test.Run(row.name, func(test *testing.T) {
			before := comparison.compared.Load()
			path := writeAgreementSource(test, "main.ts", row.source)
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			comparison.lower(test, path, loaded)
			if comparison.compared.Load() == before {
				test.Fatal("no answer compared")
			}
		})
	}
	names, viewWalkProgramsError := viewWalkPrograms()
	if viewWalkProgramsError != nil {
		test.Fatal(viewWalkProgramsError)
	}
	var programs []string
	for _, name := range names {
		if _, pinned := viewWalkPins[name]; pinned {
			continue
		}
		// Reads: go/tests/oracle/testdata/*.a
		// Reads: go/tests/oracle/testdata/*.ts
		source, readError := os.ReadFile(filepath.Join("../../tests/oracle/testdata", filepath.FromSlash(name)))
		if readError != nil {
			test.Fatal(readError)
		}
		if objectIntersectionProgramShape.Match(source) {
			programs = append(programs, name)
		}
	}
	before := comparison.compared.Load()
	// Not parallel: the lines after it read comparison.compared as the count of the corpus's answers, which only a
	// corpus finished by then has given.
	test.Run("corpus", func(test *testing.T) {
		for _, name := range programs {
			test.Run(name, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join("../../tests/oracle/testdata", filepath.FromSlash(name))
				loaded, loadError := load.Load([]string{path})
				if loadError != nil {
					return // A program that doesn't load asks nothing.
				}
				comparison.lower(test, path, loaded)
			})
		}
	})
	corpus := comparison.compared.Load() - before
	test.Logf(
		"%d answers compared, %d of them lowering %d corpus programs; %d reference walks ran past %d intersections",
		comparison.compared.Load(),
		corpus,
		len(programs),
		comparison.spent.Load(),
		objectIntersectionReferenceBudget,
	)
	// 552 at the change (J-9gf7m6c).
	if corpus < 400 {
		test.Fatalf(
			"%d answers compared over %d corpus programs, too few to stand for the corpus's intersections",
			corpus,
			len(programs),
		)
	}
}
