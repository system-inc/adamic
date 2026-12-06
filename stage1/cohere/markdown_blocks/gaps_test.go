package markdown_blocks

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

// A representationProbe is a gap TestParserRepresentationProbes runs and what it answers: Node's stdout, and the NotYet
// or refusal lowering gives while the gap stays open.
type representationProbe struct{ path, stdout, notYet, refused, refusedExact string }

// closed says the probe lowers, so it is built natively and run.
func (probe representationProbe) closed() bool {
	return probe.notYet == "" && probe.refused == "" && probe.refusedExact == ""
}

// representationProbes are the gaps TestParserRepresentationProbes runs, in order.
var representationProbes = []representationProbe{
	{path: "gaps/1_recursive_state.ts", stdout: "35\n35\n"},
	{path: "gaps/2_state_arrow_cycle.ts", stdout: "35\n35\n"},
	{path: "gaps/3_recursive_callable.ts", stdout: "1\n0\n"},
	{path: "gaps/14_missing_path_key.ts", stdout: "key=\"\" present=false\n"},
	{path: "gaps/4_structural_ranges.ts", stdout: "1\n"},
	{path: "gaps/5_conditional_panic.ts", stdout: "T\n"},
	{
		path:   "gaps/7_postfix_property.ts",
		stdout: "0\n1\n",
		notYet: "a postfix update value whose target is not a plain name",
	},
	{path: "gaps/8_generic_callback_result.ts", stdout: "value\n", notYet: "a function returning Result"},
	{
		path:   "gaps/9_mixed_path_names.ts",
		stdout: "children,0\n",
		notYet: "join on an array of objects, arrays, maps or functions",
	},
	{path: "gaps/10_multiple_push.ts", stdout: "1,2\n"},
	{path: "gaps/11_function_expression.ts", stdout: "value\n"},
	{path: "gaps/12_conditional_empty_array.ts", stdout: "0\n"},
	{path: "gaps/15_string_or.ts", stdout: "fallback\nx\n"},
	{
		path:         "gaps/16_array_shift.ts",
		stdout:       "1\n2\n",
		refusedExact: ":2:16: Adamic 0.1 refuses inherited library member shift read as an own field; prototype members are not stored in an object's shape; call the method on its receiver, or wrap that call in an arrow (unbound-method)",
	},
	{path: "gaps/17_long_optional_chain.ts", stdout: "1\n"},
}

// Not parallel: parallelMarkdown checks the markdownMemory configuration before it calls test.Parallel, so a bad
// setting fails by this test's name; existing helper controls parallel execution.
func TestParserRepresentationProbes(test *testing.T) {
	parallelMarkdown(test)
	// The fifteen probes run one after another in this test's own slot, about 5 s of one core in all. As
	// parallel subtests they queued behind the whole package for slots, and the parent ended only when
	// the last one did (346 s on the house at 8 CPUs).
	for _, gap := range representationProbes {
		// Not parallel: the probes run in turn in this test's own slot, for the reason the comment above gives.
		test.Run(gap.path, func(test *testing.T) {
			path, absolutePathError := filepath.Abs(gap.path)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			source := onNode(test, path)
			clean(test, "Node probe", source)
			equal(test, "Node probe", source.stdout, []byte(gap.stdout))
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			lowered, lowerError := lower.Lower(context.Background(), program)
			if gap.notYet != "" {
				var notYet *lower.NotYet
				if !errors.As(lowerError, &notYet) || notYet.What != gap.notYet {
					test.Fatalf("NotYet gap changed: %v; update GAPS.md", lowerError)
				}
				return
			}
			if gap.refusedExact != "" {
				var refused *lower.Refused
				if !errors.As(lowerError, &refused) || lowerError.Error() != path+gap.refusedExact {
					test.Fatalf("Exact refusal changed: %v; update GAPS.md", lowerError)
				}
				return
			}
			if gap.refused != "" {
				var refused *lower.Refused
				if !errors.As(lowerError, &refused) || !strings.Contains(refused.What, gap.refused) {
					test.Fatalf("Refused shape changed: %v; update GAPS.md", lowerError)
				}
				return
			}
			if lowerError != nil {
				test.Fatal(lowerError)
			}
			binary := filepath.Join(gapSanitized(test, gap.path), "port")
			native := sanitizedRun(test, binary)
			for _, side := range []run{native, onJavaScriptBackend(test, lowered)} {
				clean(test, "closed callable probe", side)
				equal(test, "closed callable probe", side.stdout, source.stdout)
			}
			if report := leaks(test, lowered, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
}
