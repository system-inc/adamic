package worker

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func kvCapabilityCheck(test *testing.T, name string) error {
	test.Helper()
	program, loadError := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	types, release := program.Checker(context.Background(), program.Files()[0])
	// These are compiler-rule tests, not runtime ingress: the fixture's known
	// environment declaration supplies the checked type directly. The production
	// contract is tested separately and must still stop every KV field.
	var envSymbol *ast.Symbol
	for _, node := range program.Files()[0].Statements.Nodes {
		if node.Kind == ast.KindInterfaceDeclaration && node.Name().Text() == "Environment" {
			envSymbol = types.GetSymbolAtLocation(node.Name())
		}
	}
	if envSymbol == nil {
		release()
		test.Fatal("fixture environment declaration missing")
	}
	env := types.GetDeclaredTypeOfSymbol(envSymbol)
	symbol := env.Symbol()
	checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(program, types, env, nil)
	release()
	if checkWorkerEnvironmentError == nil {
		_, ordinary := lower.LowerWorker(context.Background(), program, symbol)
		if name == "get" || name == "put" || name == "delete" {
			return ordinary
		}
		if ordinary != nil {
			test.Fatalf("ordinary lowering still stops: %v", ordinary)
		}
		test.Log("ordinary Worker lowering completed")
	}
	return checkWorkerEnvironmentError
}
func TestWorkerKvCapabilityStops(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"object_literal",
		"structural_argument",
		"parameter_default",
		"property_initializer",
		"cast",
		"let",
		"module",
		"return",
		"union",
		"optional",
		"array",
		"record",
		"generic",
		"capture",
		"callback",
		"field_write",
		"parameter_write",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			kvCapabilityCheckError := kvCapabilityCheck(test, name)
			var refused *lower.Refused
			if !errors.As(kvCapabilityCheckError, &refused) ||
				!strings.Contains(kvCapabilityCheckError.Error(), "workers:KvNamespace") {
				test.Fatalf("KV capability boundary %s: want named Refused, got %v", name, kvCapabilityCheckError)
			}
			test.Log(kvCapabilityCheckError)
		})
	}
}
func TestWorkerKvMembersAndViewsStop(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"get", "put", "delete", "reverse_view"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			kvCapabilityCheckError := kvCapabilityCheck(test, name)
			var stop *lower.NotYet
			if !errors.As(kvCapabilityCheckError, &stop) ||
				!strings.Contains(kvCapabilityCheckError.Error(), "workers:KvNamespace.") {
				test.Fatalf("KV member stop %s: %v", name, kvCapabilityCheckError)
			}
			if name == "reverse_view" && !strings.Contains(stop.What, "a member no host registration names") {
				test.Fatalf("reverse KV view missed host walk: %v", kvCapabilityCheckError)
			}
			test.Log(kvCapabilityCheckError)
		})
	}
}
func TestWorkerKvBindingReadsLower(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"const_destructure",
		"parameter_destructure",
		"local_chain",
		"optional_read",
		"alias",
		"held_awaited",
		"held_iterated",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			if kvCapabilityCheckError := kvCapabilityCheck(test, name); kvCapabilityCheckError != nil {
				test.Fatal(kvCapabilityCheckError)
			}
		})
	}
}
func TestWorkerKvFieldIdentityIsPreludeSymbol(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{"testdata/kv_capability/fake_name.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	if checkSignatureError := CheckSignature(
		context.Background(),
		program,
	); checkSignatureError == nil || !strings.Contains(checkSignatureError.Error(), "must have type exactly string") {
		test.Fatalf("KV field identity: program lookalike admitted: %v", checkSignatureError)
	}

}
func TestWorkerKvImportIsWorkerOnly(test *testing.T) {
	test.Parallel()
	compiler := workerCompilerProduct(test, nil, false)
	entry, absolutePathError := filepath.Abs("testdata/kv_capability/const_destructure.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, mode := range []string{"c", "js"} {
		command := exec.CommandContext(test.Context(), compiler, mode, entry)
		out, combinedOutputError := command.CombinedOutput()
		if combinedOutputError == nil ||
			!strings.Contains(string(out), "adamic:workers/Kv") ||
			!strings.Contains(string(out), "compile it with adamic worker") {
			test.Fatalf("KV %s import: %v: %s", mode, combinedOutputError, out)
		}
	}
}
func TestWorkerKvPurityRefusesOpaqueBindings(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{"testdata/kv_capability/pure.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	types, release := program.Checker(context.Background(), program.Files()[0])
	var symbol *ast.Symbol
	for _, node := range program.Files()[0].Statements.Nodes {
		if node.Kind == ast.KindInterfaceDeclaration && node.Name().Text() == "Environment" {
			symbol = types.GetSymbolAtLocation(node.Name())
		}
	}
	sites := map[ir.SourcePosition]bool{}
	checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(
		program,
		types,
		types.GetDeclaredTypeOfSymbol(symbol),
		sites,
	)
	release()
	if checkWorkerEnvironmentError != nil {
		test.Fatal(checkWorkerEnvironmentError)
	}
	lowered, lowerWorkerError := lower.LowerWorker(context.Background(), program, symbol)
	if lowerWorkerError != nil {
		test.Fatal(lowerWorkerError)
	}
	found := false
	for index, function := range lowered.Functions {
		if function.Name == "observe" {
			found = true
			checkPureError := CheckPure(lowered, index, sites)
			if checkPureError == nil || !strings.Contains(checkPureError.Error(), "impure: holds workers:KvNamespace") {
				test.Fatalf("KV purity: %v", checkPureError)
			}
		}
	}
	if !found {
		test.Fatal("purity fixture lost observe")
	}
}

func TestWorkerKvIngressWaitsForBridge(test *testing.T) {
	test.Parallel()
	out := filepath.Join(test.TempDir(), "worker")
	buildError := Build("testdata/kv_capability/const_destructure.a", out)
	var stop *lower.NotYet
	if !errors.As(buildError, &stop) ||
		!strings.Contains(stop.What, `environment field "KV"`) ||
		!strings.Contains(stop.What, "a Workers binding in the environment waits on the bridge's KV check") {
		test.Fatalf("KV ingress contract: want field-named bridge NotYet, got %v", buildError)
	}
	if _, statError := os.Stat(out); !os.IsNotExist(statError) {
		test.Fatalf("KV ingress wrote output: %v", statError)
	}
	test.Log(stop)
}

// Lower on #bxaz0p1: rule 3 sees only an identifier, so a static method taken through a
// member and called through a conditional is held today by unbound-method alone. This pin
// holds that stop by its own words, so if it lifts for statics that don't read this, the
// test reds before rule 3 must cover members.
func TestWorkerKvNeighborStops(test *testing.T) {
	test.Parallel()
	for name, words := range map[string]string{
		"member_conditional": "refuses a method read as a value",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
			if loadError != nil {
				test.Fatal(loadError)
			}
			types, release := program.Checker(context.Background(), program.Files()[0])
			var envSymbol *ast.Symbol
			for _, node := range program.Files()[0].Statements.Nodes {
				if node.Kind == ast.KindInterfaceDeclaration && node.Name().Text() == "Environment" {
					envSymbol = types.GetSymbolAtLocation(node.Name())
				}
			}
			if envSymbol == nil {
				release()
				test.Fatal("fixture environment declaration missing")
			}
			env := types.GetDeclaredTypeOfSymbol(envSymbol)
			checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(program, types, env, nil)
			release()
			if checkWorkerEnvironmentError != nil {
				test.Fatalf(
					"KV neighbor stop %s: the environment check now stops it, so this pin moves to that rule: %v",
					name,
					checkWorkerEnvironmentError,
				)
			}
			_, lowerWorkerError := lower.LowerWorker(context.Background(), program, env.Symbol())
			if lowerWorkerError == nil || !strings.Contains(lowerWorkerError.Error(), words) {
				test.Fatalf(
					"KV neighbor stop %s: its neighbor rule moved, so a KV rule must now cover this road: want %q, got %v",
					name,
					words,
					lowerWorkerError,
				)
			}
			test.Log(lowerWorkerError)
		})
	}
}

// Language and Lower on #bxaz0p1: a call that hands a binding to a Promise, generator or
// iterator result is consumed in the handler's own frame, judged by the call and never by its
// callee. Kept in a module array, voided or stored, it waits by name in the environment check,
// which this test reads alone: an async immediately invoked function expression or a conditional callee would
// otherwise stop later at a neighbor rule, and a mutant that let them past the check would go unseen.
// held_awaited and held_iterated, its await and for-of, lower (TestWorkerKvBindingReadsLower).
func TestWorkerKvSuspendedResultsWait(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"held_generator", "held_promise", "held_void", "held_iife", "held_conditional"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
			if loadError != nil {
				test.Fatal(loadError)
			}
			types, release := program.Checker(context.Background(), program.Files()[0])
			var envSymbol *ast.Symbol
			for _, node := range program.Files()[0].Statements.Nodes {
				if node.Kind == ast.KindInterfaceDeclaration && node.Name().Text() == "Environment" {
					envSymbol = types.GetSymbolAtLocation(node.Name())
				}
			}
			if envSymbol == nil {
				release()
				test.Fatal("fixture environment declaration missing")
			}
			checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(
				program,
				types,
				types.GetDeclaredTypeOfSymbol(envSymbol),
				nil,
			)
			release()
			var stop *lower.NotYet
			if !errors.As(checkWorkerEnvironmentError, &stop) ||
				!strings.Contains(
					checkWorkerEnvironmentError.Error(),
					"isn't awaited or iterated by a for-of in the same frame",
				) {
				test.Fatalf(
					"KV suspended result %s: want the frame NotYet from the environment check, got %v",
					name,
					checkWorkerEnvironmentError,
				)
			}
			test.Log(checkWorkerEnvironmentError)
		})
	}
}
