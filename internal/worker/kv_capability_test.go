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
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

func kvCapabilityCheck(test *testing.T, name string) error {
	test.Helper()
	p, err := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
	if err != nil {
		test.Fatal(err)
	}
	types, release := p.Checker(context.Background(), p.Files()[0])
	// These are compiler-rule tests, not runtime ingress: the fixture's known
	// environment declaration supplies the checked type directly. The production
	// contract is tested separately and must still stop every KV field.
	var envSymbol *ast.Symbol
	for _, n := range p.Files()[0].Statements.Nodes {
		if n.Kind == ast.KindInterfaceDeclaration && n.Name().Text() == "Environment" {
			envSymbol = types.GetSymbolAtLocation(n.Name())
		}
	}
	if envSymbol == nil {
		release()
		test.Fatal("fixture environment declaration missing")
	}
	env := types.GetDeclaredTypeOfSymbol(envSymbol)
	symbol := env.Symbol()
	err = lower.CheckWorkerEnvironment(p, types, env, nil)
	release()
	if err == nil {
		_, ordinary := lower.LowerWorker(context.Background(), p, symbol)
		if name == "get" || name == "put" || name == "delete" {
			return ordinary
		}
		if ordinary != nil {
			test.Fatalf("ordinary lowering still stops: %v", ordinary)
		}
		test.Log("ordinary Worker lowering completed")
	}
	return err
}
func TestWorkerKVCapabilityStops(test *testing.T) {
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
			err := kvCapabilityCheck(test, name)
			var refused *lower.Refused
			if !errors.As(err, &refused) || !strings.Contains(err.Error(), "workers:KvNamespace") {
				test.Fatalf("KV capability boundary %s: want named Refused, got %v", name, err)
			}
			test.Log(err)
		})
	}
}
func TestWorkerKVMembersAndViewsStop(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"get", "put", "delete", "reverse_view"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			err := kvCapabilityCheck(test, name)
			var stop *lower.NotYet
			if !errors.As(err, &stop) || !strings.Contains(err.Error(), "workers:KvNamespace.") {
				test.Fatalf("KV member stop %s: %v", name, err)
			}
			if name == "reverse_view" && !strings.Contains(stop.What, "a member no host registration names") {
				test.Fatalf("reverse KV view missed host walk: %v", err)
			}
			test.Log(err)
		})
	}
}
func TestWorkerKVBindingReadsLower(test *testing.T) {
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
			if err := kvCapabilityCheck(test, name); err != nil {
				test.Fatal(err)
			}
		})
	}
}
func TestWorkerKVFieldIdentityIsPreludeSymbol(test *testing.T) {
	test.Parallel()
	p, err := load.Load([]string{"testdata/kv_capability/fake_name.a"})
	if err != nil {
		test.Fatal(err)
	}
	if err = CheckSignature(
		context.Background(),
		p,
	); err == nil || !strings.Contains(err.Error(), "must have type exactly string") {
		test.Fatalf("KV field identity: program lookalike admitted: %v", err)
	}

}
func TestWorkerKVImportIsWorkerOnly(test *testing.T) {
	test.Parallel()
	compiler := workerCompilerProduct(test, nil, false)
	entry, err := filepath.Abs("testdata/kv_capability/const_destructure.a")
	if err != nil {
		test.Fatal(err)
	}
	for _, mode := range []string{"c", "js"} {
		cmd := exec.CommandContext(test.Context(), compiler, mode, entry)
		out, err := cmd.CombinedOutput()
		if err == nil ||
			!strings.Contains(string(out), "adamic/workers") ||
			!strings.Contains(string(out), "compile it with adamic worker") {
			test.Fatalf("KV %s import: %v: %s", mode, err, out)
		}
	}
}
func TestWorkerKVPurityRefusesOpaqueBindings(test *testing.T) {
	test.Parallel()
	p, err := load.Load([]string{"testdata/kv_capability/pure.a"})
	if err != nil {
		test.Fatal(err)
	}
	types, release := p.Checker(context.Background(), p.Files()[0])
	var symbol *ast.Symbol
	for _, n := range p.Files()[0].Statements.Nodes {
		if n.Kind == ast.KindInterfaceDeclaration && n.Name().Text() == "Environment" {
			symbol = types.GetSymbolAtLocation(n.Name())
		}
	}
	sites := map[ir.SourcePosition]bool{}
	err = lower.CheckWorkerEnvironment(p, types, types.GetDeclaredTypeOfSymbol(symbol), sites)
	release()
	if err != nil {
		test.Fatal(err)
	}
	lowered, err := lower.LowerWorker(context.Background(), p, symbol)
	if err != nil {
		test.Fatal(err)
	}
	found := false
	for i, f := range lowered.Functions {
		if f.Name == "observe" {
			found = true
			err = CheckPure(lowered, i, sites)
			if err == nil || !strings.Contains(err.Error(), "impure: holds workers:KvNamespace") {
				test.Fatalf("KV purity: %v", err)
			}
		}
	}
	if !found {
		test.Fatal("purity fixture lost observe")
	}
}

func TestWorkerKVIngressWaitsForBridge(test *testing.T) {
	test.Parallel()
	out := filepath.Join(test.TempDir(), "worker")
	err := Build("testdata/kv_capability/const_destructure.a", out)
	var stop *lower.NotYet
	if !errors.As(err, &stop) ||
		!strings.Contains(stop.What, `environment field "KV"`) ||
		!strings.Contains(stop.What, "a Workers binding in the environment waits on the bridge's KV check") {
		test.Fatalf("KV ingress contract: want field-named bridge NotYet, got %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		test.Fatalf("KV ingress wrote output: %v", err)
	}
	test.Log(stop)
}

// Lower on #bxaz0p1: rule 3 sees only an identifier, so a static method taken through a
// member and called through a conditional is held today by unbound-method alone. This pin
// holds that stop by its own words, so if it lifts for statics that don't read this, the
// test reds before rule 3 must cover members.
func TestWorkerKVNeighborStops(test *testing.T) {
	test.Parallel()
	for name, words := range map[string]string{
		"member_conditional": "refuses a method read as a value",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			p, err := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
			if err != nil {
				test.Fatal(err)
			}
			types, release := p.Checker(context.Background(), p.Files()[0])
			var envSymbol *ast.Symbol
			for _, n := range p.Files()[0].Statements.Nodes {
				if n.Kind == ast.KindInterfaceDeclaration && n.Name().Text() == "Environment" {
					envSymbol = types.GetSymbolAtLocation(n.Name())
				}
			}
			if envSymbol == nil {
				release()
				test.Fatal("fixture environment declaration missing")
			}
			env := types.GetDeclaredTypeOfSymbol(envSymbol)
			err = lower.CheckWorkerEnvironment(p, types, env, nil)
			release()
			if err != nil {
				test.Fatalf(
					"KV neighbor stop %s: the environment check now stops it, so this pin moves to that rule: %v",
					name,
					err,
				)
			}
			_, err = lower.LowerWorker(context.Background(), p, env.Symbol())
			if err == nil || !strings.Contains(err.Error(), words) {
				test.Fatalf(
					"KV neighbor stop %s: its neighbor rule moved, so a KV rule must now cover this road: want %q, got %v",
					name,
					words,
					err,
				)
			}
			test.Log(err)
		})
	}
}

// Language and Lower on #bxaz0p1: a call that hands a binding to a Promise, generator or
// iterator result is consumed in the handler's own frame, judged by the call and never by its
// callee. Kept in a module array, voided or stored, it waits by name in the environment check,
// which this test reads alone: an async IIFE or a conditional callee would otherwise stop later
// at a neighbor rule, and a mutant that let them past the check would go unseen.
// held_awaited and held_iterated, its await and for-of, lower (TestWorkerKVBindingReadsLower).
func TestWorkerKVSuspendedResultsWait(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"held_generator", "held_promise", "held_void", "held_iife", "held_conditional"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			p, err := load.Load([]string{filepath.Join("testdata/kv_capability", name+".a")})
			if err != nil {
				test.Fatal(err)
			}
			types, release := p.Checker(context.Background(), p.Files()[0])
			var envSymbol *ast.Symbol
			for _, n := range p.Files()[0].Statements.Nodes {
				if n.Kind == ast.KindInterfaceDeclaration && n.Name().Text() == "Environment" {
					envSymbol = types.GetSymbolAtLocation(n.Name())
				}
			}
			if envSymbol == nil {
				release()
				test.Fatal("fixture environment declaration missing")
			}
			err = lower.CheckWorkerEnvironment(p, types, types.GetDeclaredTypeOfSymbol(envSymbol), nil)
			release()
			var stop *lower.NotYet
			if !errors.As(err, &stop) ||
				!strings.Contains(err.Error(), "isn't awaited or iterated by a for-of in the same frame") {
				test.Fatalf(
					"KV suspended result %s: want the frame NotYet from the environment check, got %v",
					name,
					err,
				)
			}
			test.Log(err)
		})
	}
}
