package oracle

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/native"
	"path/filepath"
	"strings"
	"testing"
)

func init() {
	for _, name := range []string{
		"p21",
		"p60",
		"p61",
		"p23",
		"p22_adapted",
		"p59_adapted",
		"p62_adapted",
		"p135_tagged_unread",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/compiler/lower/testdata/callable_producers/" + name + ".ts", true, false})
	}
	// p22, p59, p62, p135_object_result and p135_unique_object_result are
	// Refused, not NotYet: in .a each cast tests a tag every source value has
	// (#q97a1rr). Their located diagnostics and Node controls are held by the
	// lower tests.
}

// Stale direct-function certificates must never emit a closure-code comparison.
// Inspect before clang so incompatible-pointer warnings are not a mutant kill.
func TestCallableProducerRegistryFiltersDirectFunctions(test *testing.T) {
	test.Parallel()
	path := filepath.Join(repository, "go/compiler/lower/testdata/callable_producers/p21.ts")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	injected := 0
	for viewContractIndex := range program.ViewContracts {
		if !program.ViewContracts[viewContractIndex].ProducerCertified {
			continue
		}
		for index, function := range program.Functions {
			if !function.Closure || function.Receiver {
				program.ViewContracts[viewContractIndex].Functions = append(
					program.ViewContracts[viewContractIndex].Functions,
					index,
				)
				injected++
			}
		}
	}
	if injected == 0 {
		test.Fatal("no direct function control")
	}
	code := native.C(program)
	for index, function := range program.Functions {
		if function.Closure && !function.Receiver {
			continue
		}
		declaration := strings.Join(function.Source.Declaration, "_")
		if declaration == "" {
			declaration = function.Name
		}
		for _, field := range []string{"code", "counted_code"} {
			if strings.Contains(
				code,
				fmt.Sprintf("->%s == %s", field, emittedFunctionSymbol(test, code, declaration)),
			) {
				test.Fatalf("direct function %d compared as closure code", index)
			}
		}
	}
}
