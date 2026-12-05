package lint

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
)

const compilerAgreementCheckerGroupBudgetMillis = 10_000
const compilerAgreementCheckerGroupCount = 28

// Standalone checker.ts native CPU prices, rounded up to milliseconds: 6ef6b9dc,
// Clang 20.1.8, -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all,
// native_runtime.Options{Sanitize:true, Jobs:1}, Split=false, CPU 0, one core. The cut
// consumes these prices in production dispatch order; they are not group IDs.
var compilerAgreementCheckerPrices = map[string]int{
	// default-param-last: measured on this port over pinned checker.ts, CPU 0, Clang 20.1.8;
	// -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all, Split=false, Jobs=1.
	"default-param-last": 2516,
	// no-useless-rename: measured on this port over pinned checker.ts, CPU 0, Clang 20.1.8;
	// -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all, Split=false, Jobs=1.
	"no-useless-rename": 2613,
	// no-unused-labels: measured on this port over pinned checker.ts, CPU 0, Clang 20.1.8;
	// -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all, Split=false, Jobs=1.
	"no-unused-labels": 3829,
	// no-extra-bind: measured on this port over pinned checker.ts, CPU 0, Clang 20.1.8;
	// -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all, Split=false, Jobs=1.
	"no-extra-bind": 2588,
	// no-cond-assign: measured on this port over pinned checker.ts, CPU 0, Clang 20.1.8;
	// -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all, Split=false, Jobs=1.
	"no-cond-assign":                                    2710,
	"no-debugger":                                       2578,
	"no-empty":                                          2481,
	"eqeqeq":                                            2576,
	"no-var":                                            2409,
	"no-duplicate-case":                                 2460,
	"no-octal-escape":                                   2423,
	"no-unexpected-multiline":                           2469,
	"no-unused-private-class-members":                   2394,
	"no-useless-constructor":                            2462,
	"prefer-template":                                   3745,
	"react-forward-ref-uses-ref":                        2555,
	"react-jsx-no-comment-textnodes":                    2514,
	"react-no-find-dom-node":                            2592,
	"react-no-is-mounted":                               2552,
	"react-no-redundant-should-component-update":        2493,
	"typescript-adjacent-overload-signatures":           2568,
	"typescript-init-declarations":                      2410,
	"typescript-method-signature-style":                 3782,
	"typescript-no-this-alias":                          2441,
	"typescript-no-wrapper-object-types":                4019,
	"typescript-prefer-literal-enum-member":             2446,
	"adamic-no-type-predicate":                          2409,
	"base-boundary-no-global-container":                 2580,
	"base-consistency-no-console":                       2423,
	"base-consistency-no-hand-built-declared-error":     2514,
	"base-consistency-require-pagination-argument-name": 2514,
	"max-classes-per-file":                              2455,
	"max-depth":                                         2574,
	"max-nested-callbacks":                              2476,
	"nexus-consistency-no-abbreviated-identifier":       3926,
	"nexus-consistency-no-ambiguous-identifier":         2649,
	"nexus-consistency-no-enum":                         2416,
	"nexus-consistency-no-for-in":                       2477,
	"nexus-consistency-no-long-line-comment":            5246,
	"nexus-consistency-no-multiline-arrow-function":     6720,
	"nexus-consistency-no-shouting":                     3511,
	"nexus-consistency-no-single-line-jsdoc":            5137,
	"nexus-consistency-no-stuttering-name":              2702,
	"nexus-consistency-require-type-suffix":             2640,
	"no-await-in-loop":                                  2551,
	"no-bitwise":                                        2521,
	"no-caller":                                         2375,
	"no-continue":                                       2629,
	"no-div-regex":                                      2631,
	"no-empty-character-class":                          2533,
	"no-empty-pattern":                                  2448,
	"no-empty-static-block":                             2508,
	"no-ex-assign":                                      2580,
	"no-iterator":                                       2591,
	"no-labels":                                         2585,
	"no-multi-assign":                                   2515,
	"no-negated-condition":                              2520,
	"no-new":                                            2401,
	"no-plusplus":                                       2646,
	"no-proto":                                          2506,
	"no-return-assign":                                  2446,
	"no-script-url":                                     2504,
	"no-self-compare":                                   2832,
	"no-sequences":                                      2526,
	"no-sparse-arrays":                                  2608,
	"no-template-curly-in-string":                       2483,
	"no-underscore-dangle":                              2491,
	"no-unneeded-ternary":                               3773,
	"no-unsafe-finally":                                 2627,
	"no-unsafe-negation":                                2634,
	"no-unsafe-optional-chaining":                       2793,
	"no-useless-catch":                                  2539,
	"no-useless-concat":                                 2502,
	"no-warning-comments":                               3200,
	"no-with":                                           2519,
	"prefer-destructuring":                              3952,
	"require-yield":                                     2456,
	"unicode-bom":                                       2558,
	"vars-on-top":                                       2685,
}

type compilerAgreementCheckerGroup struct {
	rules  []registry.Descriptor
	millis int
}

// A comma at each end distinguishes a set even when it has only one rule.
// The port and Go manifest driver filter their existing registry in place, so
// selecting a group cannot reorder listeners or give each rule a separate tree.
func (group compilerAgreementCheckerGroup) selection() string {
	names := make([]string, len(group.rules))
	for index, rule := range group.rules {
		names[index] = rule.Name
	}
	return "," + strings.Join(names, ",") + ","
}

func compilerAgreementCutCheckerGroups(descriptors []registry.Descriptor) ([]compilerAgreementCheckerGroup, error) {
	var groups []compilerAgreementCheckerGroup
	var current compilerAgreementCheckerGroup
	for _, descriptor := range descriptors {
		price := compilerAgreementCheckerPrices[descriptor.Slug]
		if price <= 0 || price > compilerAgreementCheckerGroupBudgetMillis {
			return nil, fmt.Errorf(
				"rule %s has standalone price %d ms; measure it before cutting groups",
				descriptor.Slug,
				price,
			)
		}
		if len(current.rules) > 0 && current.millis+price > compilerAgreementCheckerGroupBudgetMillis {
			groups = append(groups, current)
			current = compilerAgreementCheckerGroup{}
		}
		current.rules = append(current.rules, descriptor)
		current.millis += price
	}
	if len(current.rules) > 0 {
		groups = append(groups, current)
	}
	for part, group := range groups {
		if group.millis <= 0 || group.millis > compilerAgreementCheckerGroupBudgetMillis {
			return nil, fmt.Errorf("checker group %d costs %d ms", part, group.millis)
		}
	}
	if compilerAgreementCheckerGroupUnionError := compilerAgreementCheckerGroupUnion(
		groups,
		descriptors,
	); compilerAgreementCheckerGroupUnionError != nil {
		return nil, compilerAgreementCheckerGroupUnionError
	}
	return groups, nil
}

func compilerAgreementCheckerGroupUnion(
	groups []compilerAgreementCheckerGroup,
	descriptors []registry.Descriptor,
) error {
	known := map[string]bool{}
	for _, descriptor := range descriptors {
		known[descriptor.Name] = true
	}
	seen := map[string]int{}
	var order []string
	for part, group := range groups {
		if len(group.rules) == 0 {
			return fmt.Errorf("checker group %d is empty", part)
		}
		for _, rule := range group.rules {
			if !known[rule.Name] {
				return fmt.Errorf("checker group %d contains unregistered rule %s", part, rule.Name)
			}
			seen[rule.Name]++
			order = append(order, rule.Name)
		}
	}
	for _, descriptor := range descriptors {
		if seen[descriptor.Name] != 1 {
			return fmt.Errorf(
				"rule %s is in %d checker groups, want exactly one",
				descriptor.Name,
				seen[descriptor.Name],
			)
		}
	}
	for index, descriptor := range descriptors {
		if order[index] != descriptor.Name {
			return fmt.Errorf("checker groups reorder production rule %s at %d", descriptor.Name, index)
		}
	}
	return nil
}

func compilerAgreementCombinedGroups(test *testing.T) []compilerAgreementCheckerGroup {
	test.Helper()
	groups, compilerAgreementCutCheckerGroupsError := compilerAgreementCutCheckerGroups(prepareRegistry(test, "."))
	if compilerAgreementCutCheckerGroupsError != nil {
		test.Fatal(compilerAgreementCutCheckerGroupsError)
	}
	if len(groups) != compilerAgreementCheckerGroupCount {
		test.Fatalf(
			"greedy cut made %d checker groups, want %d; update the part declarations with the measured cut",
			len(groups),
			compilerAgreementCheckerGroupCount,
		)
	}
	return groups
}

// compilerAgreementCheckerSideGroups is checker/all's parts on side: a side split into as many parts as there are
// groups (1 and 4) runs each measured group as a part of its own, and a side split into fewer (2 and 3) runs
// consecutive runs of those groups, each merged into one selection. A part keeps production order, as every group does,
// so a merged selection filters the registry as one group would.
func compilerAgreementCheckerSideGroups(test *testing.T, side int) []compilerAgreementCheckerGroup {
	test.Helper()
	groups := compilerAgreementCombinedGroups(test)
	count := compilerAgreementSplitParts(compilerAgreementCheckerAllOwner, side)
	if count <= 0 || count > len(groups) {
		test.Fatalf("checker/all's side %d is split into %d parts of %d groups", side, count, len(groups))
	}
	parts := make([]compilerAgreementCheckerGroup, count)
	for part := range parts {
		for _, group := range groups[part*len(groups)/count : (part+1)*len(groups)/count] {
			parts[part].rules = append(parts[part].rules, group.rules...)
			parts[part].millis += group.millis
		}
	}
	if compilerAgreementCheckerGroupUnionError := compilerAgreementCheckerGroupUnion(
		parts,
		prepareRegistry(test, "."),
	); compilerAgreementCheckerGroupUnionError != nil {
		test.Fatalf("checker/all side %d: %v", side, compilerAgreementCheckerGroupUnionError)
	}
	return parts
}

// Every side expands the single checker/all case into its parts (compilerAgreementCheckerSideGroups), each part a case
// of its own with its own live Go answer.
func compilerAgreementSideCases(test *testing.T, cases []compilerAgreementCase, side int) []compilerAgreementCase {
	groups := compilerAgreementCheckerSideGroups(test, side)
	expanded := make([]compilerAgreementCase, 0, len(cases)+len(groups)-1)
	for _, agreementCase := range cases {
		if agreementCase.key == compilerAgreementCheckerKey && agreementCase.rule == "all" {
			for part, group := range groups {
				grouped := agreementCase
				grouped.rule = group.selection()
				grouped.group = part + 1
				expanded = append(expanded, grouped)
			}
		} else {
			expanded = append(expanded, agreementCase)
		}
	}
	return expanded
}

// compilerAgreementCheckerGroupRun is also the entry for a sanitizer witness:
// pass its native mutant binary here to run the exact same group and Go row.
// Executable preparation belongs to a keyed product, outside this helper's work.
func compilerAgreementCheckerGroupRun(test *testing.T, part int, binary string) (got, want execution) {
	test.Helper()
	groups := compilerAgreementCombinedGroups(test)
	if part < 0 || part >= len(groups) {
		test.Fatalf("invalid checker group %d", part)
	}
	owned := compilerAgreementCheckerAllOwned(test)
	if len(owned) != 1 {
		test.Fatalf("checker/all has %d cases, want one", len(owned))
	}
	group := groups[part]
	path := manifest(test, []string{owned[0].path + "\t" + group.selection()})
	oracle := lintGoOracleProduct(test)
	started := time.Now()
	defer func() { test.Logf("own work: %.3fs", time.Since(started).Seconds()) }()
	want = execute(test, "", oracle, "--manifest", path)
	got = execute(test, "", binary, "--manifest", path)
	test.Logf(
		"side 4: %s, oracle %s, checker group %d, %d rules, standalone price %d ms",
		got.duration,
		want.duration,
		part,
		len(group.rules),
		group.millis,
	)
	return got, want
}

const compilerAgreementCombinedOutputFrom = "Unexpected use of"
const compilerAgreementCombinedOutputTo = "PLANTED witness unexpected use of"
const compilerAgreementCombinedOutputFile = "rules/no-bitwise/rule.ts"

func compilerAgreementCombinedOutputNative(test *testing.T) string {
	test.Helper()
	options := native_runtime.Options{Sanitize: true, Jobs: 1}
	flags := append(
		native_runtime.Flags(options),
		"Split=false",
		"Jobs=1",
		compilerAgreementCombinedOutputFile,
		compilerAgreementCombinedOutputFrom,
		compilerAgreementCombinedOutputTo,
	)
	inputs := compilerAgreementInputs(test, "compiler-agreement-combined-output-mutant-v1", flags)
	inputs.Files = append(
		append([]string(nil), inputs.Files...),
		"stage1/cohere/lint/compiler_stage1_combined_sanitized_test.go",
		"stage1/cohere/lint/lint_test.go",
	)
	product := compilerAgreementProduct(test, inputs, func(directory string) error {
		source, temporaryDirectoryError := os.MkdirTemp("", "compiler-agreement-output-mutant-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		// Ignored: the directory holds only a mutant copy of the port in the system's temporary directory, read
		// before this returns, so one left behind costs disk and changes no product.
		defer os.RemoveAll(source)
		copyPort(
			test,
			source,
			compilerAgreementCombinedOutputFrom,
			compilerAgreementCombinedOutputTo,
			compilerAgreementCombinedOutputFile,
		)
		prepareRegistry(test, source)
		program, loadError := load.Load([]string{filepath.Join(source, "main.ts")})
		if loadError != nil {
			return loadError
		}
		lowered, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		cSource := native.C(lowered)
		if writeError := os.WriteFile(filepath.Join(directory, "lint.c"), []byte(cSource), 0o644); writeError != nil {
			return writeError
		}
		return native.Build(cSource, filepath.Join(directory, "lint"), options)
	})
	return filepath.Join(product, "lint")
}

func TestProduct_CompilerAgreementCombinedOutputMutant(test *testing.T) {
	test.Parallel()
	compilerAgreementMeasureProduct(test, func(test *testing.T) string {
		binary := compilerAgreementCombinedOutputNative(test)
		requireLintArtifacts(test, filepath.Dir(binary), "lint.c")
		requireLintExecutable(test, binary)
		return binary
	})
}

func compilerAgreementCombinedOutputWitness(test *testing.T, part int) {
	test.Helper()
	binary := compilerAgreementCombinedOutputNative(test)
	got, want := compilerAgreementCheckerGroupRun(test, part, binary)
	red := false
	for _, rule := range compilerAgreementCombinedGroups(test)[part].rules {
		if rule.Slug == "no-bitwise" {
			red = true
		}
	}
	equal := bytes.Equal(got.output, want.output)
	if equal == red {
		test.Fatalf(
			"output mutant group %d agreement=%t, want agreement=%t: %s",
			part,
			equal,
			!red,
			difference(got.output, want.output),
		)
	}
	test.Logf("output mutant group %d: agreement=%t; no-bitwise owner=%t", part, equal, red)
}

var compilerAgreementCombinedWitnessWrapper = regexp.MustCompile(
	`(?m)^func TestCompilerAndStage1AgreeCombinedOutputWitness_([0-9]+)\(test \*testing.T\) \{\s*test.Parallel\(\)\s*compilerAgreementCombinedOutputWitness\(test, ([0-9]+)\)\s*\}`,
)
var compilerAgreementCombinedWitnessDeclaration = regexp.MustCompile(
	`(?m)^func TestCompilerAndStage1AgreeCombinedOutputWitness_[0-9]+\(`,
)

func TestCompilerAndStage1AgreeCombinedGroupsUnion(test *testing.T) {
	test.Parallel()
	descriptors := prepareRegistry(test, ".")
	groups := compilerAgreementCombinedGroups(test)
	if compilerAgreementCheckerGroupUnionError := compilerAgreementCheckerGroupUnion(
		groups,
		descriptors,
	); compilerAgreementCheckerGroupUnionError != nil {
		test.Fatal(compilerAgreementCheckerGroupUnionError)
	}
	// Exercise the same validator on actual dropped and duplicated memberships.
	for _, mutant := range []string{"dropped", "duplicated", "empty"} {
		broken := append([]compilerAgreementCheckerGroup(nil), groups...)
		broken[0].rules = append([]registry.Descriptor(nil), groups[0].rules...)
		switch mutant {
		case "dropped":
			broken[0].rules = broken[0].rules[1:]
		case "duplicated":
			broken[0].rules = append(broken[0].rules, broken[0].rules[0])
		case "empty":
			broken[0].rules = nil
		}
		if compilerAgreementCheckerGroupUnionError := compilerAgreementCheckerGroupUnion(
			broken,
			descriptors,
		); compilerAgreementCheckerGroupUnionError == nil {
			test.Fatalf("%s membership survived checker group union", mutant)
		}
	}
	source, readError := os.ReadFile("compiler_stage1_combined_sanitized_test.go")
	if readError != nil {
		test.Fatal(readError)
	}
	wrappers := compilerAgreementCombinedWitnessWrapper.FindAllSubmatch(source, -1)
	if len(wrappers) != len(groups) ||
		len(compilerAgreementCombinedWitnessDeclaration.FindAll(source, -1)) != len(wrappers) {
		test.Fatalf("%d output witness wrappers for %d groups", len(wrappers), len(groups))
	}
	seen := map[int]bool{}
	for _, wrapper := range wrappers {
		part, partError := strconv.Atoi(string(wrapper[1]))
		if partError != nil {
			test.Fatalf("output witness group %s: %v", wrapper[1], partError)
		}
		runs, runsError := strconv.Atoi(string(wrapper[2]))
		if runsError != nil {
			test.Fatalf("output witness group %s runs %s: %v", wrapper[1], wrapper[2], runsError)
		}
		if part != runs || part >= len(groups) || seen[part] {
			test.Fatalf("invalid output witness group %s runs %s", wrapper[1], wrapper[2])
		}
		seen[part] = true
	}
	test.Logf(
		"union: %d registered rules in exactly one of %d consecutive checker groups; each group has an output witness",
		len(descriptors),
		len(groups),
	)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_00(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 0)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_01(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 1)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_02(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 2)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_03(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 3)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_04(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 4)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_05(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 5)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_06(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 6)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_07(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 7)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_08(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 8)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_09(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 9)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_10(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 10)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_11(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 11)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_12(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 12)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_13(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 13)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_14(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 14)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_15(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 15)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_16(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 16)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_17(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 17)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_18(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 18)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_19(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 19)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_20(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 20)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_21(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 21)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_22(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 22)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_23(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 23)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_24(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 24)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_25(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 25)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_26(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 26)
}

func TestCompilerAndStage1AgreeCombinedOutputWitness_27(test *testing.T) {
	test.Parallel()
	compilerAgreementCombinedOutputWitness(test, 27)
}
