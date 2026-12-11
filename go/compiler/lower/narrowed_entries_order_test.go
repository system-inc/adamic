package lower

import (
	"context"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// narrowedEntriesOrderSource declares a predicate's view target, a union holding it, and a type that doesn't.
const narrowedEntriesOrderSource = `interface Wide { a: number }
interface Other { b: string }
type Either = Wide | Other;
`

// narrowedEntries asks typeHolds of every type a local's reads were narrowed to, in order of local and then type id,
// so a run executes the same functions however Go's maps order them (#y16edtx). Local 1 is narrowed to Wide, the
// target, and to Either, a union holding it; Wide's id comes first, so a typeHolds behind the `||` skips Either, and
// membersHold with it. Local 2 is narrowed to Other alone. The call is made again and again, since one map order can
// come out sorted by chance.
//
// Not parallel: typeHoldsAsked is shown every typeHolds of the package while it's set, and no parallel test runs
// beside a sequential one.
func TestNarrowedEntriesAsksEveryNarrowedTypeInOrder(test *testing.T) {
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", narrowedEntriesOrderSource)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), file)
	defer release()
	declared := func(kind ast.Kind, name string) *checker.Type {
		statement := namedStatement(file.Statements.Nodes, kind, name)
		if statement == nil {
			test.Fatalf("no declaration of %s", name)
		}
		return typeChecker.GetTypeAtLocation(statement.Name())
	}
	wide := declared(ast.KindInterfaceDeclaration, "Wide")
	either := declared(ast.KindTypeAliasDeclaration, "Either")
	other := declared(ast.KindInterfaceDeclaration, "Other")
	if either.Flags()&checker.TypeFlagsUnion == 0 {
		test.Fatalf("Either is %s, want a union", typeChecker.TypeToString(either))
	}
	if wide.Id() >= either.Id() {
		test.Fatalf(
			"Wide's id %d isn't before Either's %d, so a short-circuit would ask Either first "+
				"and the test proves nothing",
			wide.Id(),
			either.Id(),
		)
	}
	narrowedLowering := &lowering{checker: typeChecker, program: program}
	narrowedLowering.narrowedReads = map[int]map[int]*checker.Type{
		1: {int(wide.Id()): wide, int(either.Id()): either},
		2: {int(other.Id()): other},
	}
	var asked []*checker.Type
	record := func(asking *lowering, held *checker.Type) {
		if asking == narrowedLowering {
			asked = append(asked, held)
		}
	}
	typeHoldsAsked.Store(&record)
	test.Cleanup(func() { typeHoldsAsked.Store(nil) })
	want := []*checker.Type{wide, either, other}
	for run := range 20 {
		asked = nil
		locals := map[int]bool{}
		if !narrowedLowering.narrowedEntries(wide, locals) {
			test.Fatalf("run %d: narrowedEntries says a field read was narrowed, with none", run)
		}
		if !locals[1] || locals[2] {
			test.Fatalf("run %d: entry locals %v, want local 1 alone", run, locals)
		}
		if len(asked) != len(want) {
			test.Fatalf(
				"run %d: typeHolds asked of %s, want %s",
				run,
				typeNames(typeChecker, asked),
				typeNames(typeChecker, want),
			)
		}
		for index := range want {
			if asked[index] != want[index] {
				test.Fatalf(
					"run %d: typeHolds asked of %s, want %s",
					run,
					typeNames(typeChecker, asked),
					typeNames(typeChecker, want),
				)
			}
		}
	}
}

// typeNames names each of types, in order, for a test's message.
func typeNames(typeChecker *checker.Checker, types []*checker.Type) []string {
	names := make([]string, len(types))
	for index, held := range types {
		names[index] = typeChecker.TypeToString(held)
	}
	return names
}
