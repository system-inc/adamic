package oracle

import (
	"path/filepath"
	"testing"
)

// A program namespace read as a value is one object, made at the start of its block (#67jk7wq). tsc's
// tracing shape and the object's identity, within a module and across an import, hold to Node natively,
// sanitized with leaks checked, and on the JavaScript backend.
func TestNamespaceValueAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, program := range []string{"tracing/main.a", "identity/main.a", "literal.a"} {
		test.Run(program, func(test *testing.T) {
			test.Parallel()
			generatorAgrees(test, "go/tests/oracle/testdata/namespace_value/"+program)
		})
	}
	// stage3's own tracing-escape fixture, tsc's tracing.ts shape cut down, whose status.json row this
	// change moved to Compiles: TestFixturesNamespaces holds it natively, sanitized and leak-checked, and
	// this holds it on the JavaScript backend too.
	test.Run("stage3/10_tracing_escape.a", func(test *testing.T) {
		test.Parallel()
		generatorAgrees(test, "go/tests/typescript/fixtures/namespaces/10_tracing_escape.a")
	})
}

// The name read as a value before its block ran, through an edge the initialization walk can't follow,
// is stopped by the namespace's readiness where Node reads undefined and goes on: native stops there,
// exit 70, and the JavaScript backend, carrying the same check, stops with it.
func TestNamespaceValueReadBeforeItsBlockIsChecked(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/namespace_value/premature.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	node := onNode(test, path)
	native, _ := natively(test, program)
	backend := onJavaScriptBackend(test, program)
	if native.exitCode != 70 || node.exitCode == 70 {
		test.Errorf(
			"want the readiness check to stop natively (exit 70) where Node runs on: native %d, stdout %q, stderr %q; Node %d",
			native.exitCode,
			native.stdout,
			native.stderr,
			node.exitCode,
		)
	}
	if difference := disagreement(backend, native); difference != "" {
		test.Errorf(
			"%s\nbackend: exit %d, stdout %q, stderr %q\nnative:  exit %d, stdout %q, stderr %q",
			difference,
			backend.exitCode,
			backend.stdout,
			backend.stderr,
			native.exitCode,
			native.stdout,
			native.stderr,
		)
	}
}
