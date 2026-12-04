package lane

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
)

// The two Python suites phase:stage3 ran beside the upstream suite are Go tests of their own, so Planner places each
// like any other test and a red names it: apply's tests (stage3/test_apply.py, whose ordinary-apply case adapts
// 00-setup alone) and the lane's checker and table tests. The lane's normalize-api.cjs reads stage3/api's install,
// which a tree holds, so neither needs the phase's npm ci. The lane's other suites, which only hand-run prove_*.py
// scripts ever ran, run beside them (#mpesmv7): a suite no gate runs can't fail.

// Explicit names make a newly discovered test red until a group takes it. Keep the
// module literal in each wrapper so the stage3 suite census still sees test_apply.
// The checkout case alone exceeds six seconds; splitting its wrapper cannot divide it.
var applyPythonGroups = map[string][]string{
	"TestApplyCheckoutPython": {
		"test_apply.ApplyCheckoutTests.test_ordinary_apply_leaves_git_clean",
	},
	"TestApplyProductPython": {
		"test_apply.ProductTests.test_adapt_checkout_refuses_a_dirty_checkout",
		"test_apply.ProductTests.test_build_with_pinned_packages_never_runs_npm",
		"test_apply.ProductTests.test_build_without_api_packages_installs_nothing",
		"test_apply.ProductTests.test_corrupt_product_never_builds",
		"test_apply.ProductTests.test_existing_output_is_refused",
		"test_apply.ProductTests.test_failed_adaptation_leaves_no_output_and_a_rerun_starts_over",
		"test_apply.ProductTests.test_input_key_covers_all_inputs",
		"test_apply.ProductTests.test_manifest_mutant_is_rejected",
		"test_apply.ProductTests.test_missing_product_builds_and_reports",
		"test_apply.ProductTests.test_new_adaptation_directory_changes_hash",
		"test_apply.ProductTests.test_only_manifest_absence_is_a_cache_miss",
		"test_apply.ProductTests.test_packages_come_installed_from_the_lockfile",
		"test_apply.ProductTests.test_packages_digest_pins_every_byte",
		"test_apply.ProductTests.test_payload_manifest_mutant_is_rejected",
		"test_apply.ProductTests.test_payload_mutant_is_rejected",
		"test_apply.ProductTests.test_publish_hook_describes_local_payloads",
		"test_apply.ProductTests.test_restore_fetches_verified_product",
		"test_apply.ProductTests.test_shards_partition_every_case",
		"test_apply.ProductTests.test_symlinked_directory_digests_as_its_link",
		"test_apply.ProductTests.test_typescript_source_is_the_pinned_gate_input",
		"test_apply.ProductTests.test_unconfigured_cold_cache_builds_without_remote_read",
		"test_apply.ProductTests.test_unkeyed_parser_override_is_refused",
		"test_apply.ProductTests.test_write_table_is_explicit",
	},
	"TestApplyProofShardPython": {
		"test_apply.Family25Tests.test_call_written_read_adapter",
		"test_apply.ProofShardTests.test_every_indexed_read_file_has_one_shard",
	},
}

func TestApplyCheckoutPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3", "test_apply")
}

func TestApplyProductPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3", "test_apply")
}

func TestApplyProofShardPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3", "test_apply")
}

// Read the actual wrappers, not just the selector table: deleting a wrapper must
// leave its group and its test names red even while other wrappers keep the module covered.
func TestApplyPythonGroupsCoverEveryTestOnce(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	parsed, parseFileError := parser.ParseFile(
		token.NewFileSet(),
		filepath.Join(root, "stage3/lane/python_test.go"),
		nil,
		0,
	)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	active := map[string]bool{}
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, "TestApply") || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 3 {
				return true
			}
			name, ok := call.Fun.(*ast.Ident)
			if !ok || name.Name != "runPython" {
				return true
			}
			directory, directoryOk := call.Args[1].(*ast.BasicLit)
			module, moduleOk := call.Args[2].(*ast.BasicLit)
			if directoryOk && moduleOk && directory.Value == `"stage3"` && module.Value == `"test_apply"` {
				active[function.Name.Name] = true
			}
			return true
		})
	}
	counts := map[string]int{}
	for group, names := range applyPythonGroups {
		if !active[group] {
			test.Errorf("apply group %s has no wrapper; tests: %s", group, strings.Join(names, ", "))
			continue
		}
		for _, name := range names {
			counts[name]++
		}
	}
	for group := range active {
		if len(applyPythonGroups[group]) == 0 {
			test.Errorf("apply wrapper %s has no test names", group)
		}
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := boundedPython(timeoutContext, filepath.Join(root, "stage3"), "-E", "-S", "-B", "-c", `
import json, unittest, test_apply
def names(suite):
    for test in suite:
        if isinstance(test, unittest.TestSuite):
            yield from names(test)
        else:
            yield test.id()
print(json.dumps(sorted(names(unittest.defaultTestLoader.loadTestsFromModule(test_apply)))))
`)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("discover apply tests: %v\n%s", combinedOutputError, output)
	}
	var discovered []string
	if decodeError := json.Unmarshal(output, &discovered); decodeError != nil {
		test.Fatalf("decode apply tests: %v\n%s", decodeError, output)
	}
	for _, name := range discovered {
		if counts[name] != 1 {
			test.Errorf("%s covered %d times, want exactly once", name, counts[name])
		}
		delete(counts, name)
	}
	for name := range counts {
		test.Errorf("apply group names undiscovered test %s", name)
	}
	slices.Sort(discovered)
	test.Logf(
		"%d apply tests covered by %d wrappers:\n%s",
		len(discovered),
		len(active),
		strings.Join(discovered, "\n"),
	)
}

// Each lane suite is a test of its own, so a red names the suite and a test's tail is one suite's, never eight's
// under one bound.

func TestLaneCheckPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_check")
}

// Keep each group below 25 seconds on one processor, including cases that invoke
// the generator more than once. Every case retains its own proof tree and process.
var generateApiPythonGroups = map[string][]string{
	"TestLaneGenerateApiAfterOptionalCompositionPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_after_optional_composes_and_guard_accepts",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_after_optional_requires_adaptation_20_suffix",
	},
	"TestLaneGenerateApiAfterOptionalRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_after_optional_preserves_suffix",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_after_optional_requires_property_signature",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_after_optional_rejects_replace",
	},
	"TestLaneGenerateApiPropertyGuardsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_line_applied_and_guard_accepts",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_applied_and_guard_accepts",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_undo_is_rejected",
	},
	"TestLaneGenerateApiMemberGuardsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_member_applied_and_guard_accepts",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_member_undo_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_member_before_requires_full_text",
	},
	"TestLaneGenerateApiInsertGuardsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_insert_applied_and_guard_accepts",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_insert_undo_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_function_return_applied_and_guard_accepts",
	},
	"TestLaneGenerateApiOwnerRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_ambiguous_path_without_line_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_ambiguous_owner",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_missing_owner",
	},
	"TestLaneGenerateApiLineRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_wrong_line_names_path_and_line",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_non_integer_line_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_before_mismatch_names_row",
	},
	"TestLaneGenerateApiClaimRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_duplicate_claim",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_hard_coded_claim",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_invalid_replace_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_overloaded_function_is_rejected",
	},
	"TestLaneGenerateApiInsertDeclarationRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_insert_non_declaration_is_rejected",
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_insert_existing_name_is_rejected",
	},
	"TestLaneGenerateApiInsertFieldRejectionsPython": {
		"test_generate_api.ApiSanctionGeneratorTests.test_api_sanction_insert_invalid_fields_are_rejected",
	},
}

func TestLaneGenerateApiAfterOptionalCompositionPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiAfterOptionalRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiPropertyGuardsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiMemberGuardsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiInsertGuardsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiOwnerRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiLineRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiClaimRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiInsertDeclarationRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiInsertFieldRejectionsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_generate_api")
}

func TestLaneGenerateApiPythonGroupsCoverEveryTestOnce(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	parsed, parseFileError := parser.ParseFile(
		token.NewFileSet(),
		filepath.Join(root, "stage3/lane/python_test.go"),
		nil,
		0,
	)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	active := map[string]bool{}
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, "Test") || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 3 {
				return true
			}
			name, ok := call.Fun.(*ast.Ident)
			if !ok || name.Name != "runPython" {
				return true
			}
			directory, directoryOk := call.Args[1].(*ast.BasicLit)
			module, moduleOk := call.Args[2].(*ast.BasicLit)
			if directoryOk && moduleOk && directory.Value == `"stage3/lane"` && module.Value == `"test_generate_api"` {
				active[function.Name.Name] = true
			}
			return true
		})
	}
	counts := map[string]int{}
	for group, names := range generateApiPythonGroups {
		if !active[group] {
			test.Errorf("generator group %s has no wrapper", group)
			continue
		}
		for _, name := range names {
			counts[name]++
		}
	}
	for group := range active {
		if len(generateApiPythonGroups[group]) == 0 {
			test.Errorf("generator wrapper %s has no test names", group)
		}
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := boundedPython(
		timeoutContext,
		filepath.Join(repositoryRoot(test), "stage3/lane"),
		"-E",
		"-S",
		"-B",
		"-c",
		`
import json, unittest, test_generate_api
def names(suite):
    for test in suite:
        if isinstance(test, unittest.TestSuite):
            yield from names(test)
        else:
            yield test.id()
print(json.dumps(list(names(unittest.defaultTestLoader.loadTestsFromModule(test_generate_api)))))
`,
	)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("discover generator tests: %v\n%s", combinedOutputError, output)
	}
	var discovered []string
	if decodeError := json.Unmarshal(output, &discovered); decodeError != nil {
		test.Fatal(decodeError)
	}
	for _, name := range discovered {
		if counts[name] != 1 {
			test.Errorf("%s covered %d times, want exactly once", name, counts[name])
		}
		delete(counts, name)
	}
	for name := range counts {
		test.Errorf("generator group names undiscovered test %s", name)
	}
	test.Logf("%d generator tests covered by %d wrappers", len(discovered), len(active))
}

func TestLaneSanctionedApiFreshnessPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_sanctioned_api_freshness")
}

func TestUpstreamLedgerPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_upstream_ledger")
}

func TestLaneTablePython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_table")
}

func TestLaneArtifactPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_artifact")
}

func TestLaneCaseObserverPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_case_observer")
}

func TestLaneMeasurePlanPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_measure_plan")
}

func TestLaneProfilePython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_profile")
}

func TestLaneShardsPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_shards")
}

func TestLaneWorkerEnvironmentPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/lane", "test_worker_environment")
}

// stage3's other suites run from their own directories, which their imports name (caches, verdict's run and census,
// the scanner driver's runner), so each is a test of its own here (#mpesmv7).

func TestCachesPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3", "test_caches")
}

func TestVerdictPython(test *testing.T) {
	test.Parallel()
	test.Logf("%s", runPythonCommand(test, "stage3/verdict", nil, "test_verdict.py"))
}

func TestVerdictAcceptanceRegenerationPython(test *testing.T) {
	test.Parallel()
	source := verdictRegenerationSource(test)
	test.Logf("%s", runPythonCommand(
		test,
		"stage3/verdict",
		source,
		"test_regeneration.py",
		"Regeneration.test_acceptance_regenerates",
	))
}

func TestVerdictUpstreamRegenerationPython(test *testing.T) {
	test.Parallel()
	source := verdictRegenerationSource(test)
	test.Logf("%s", runPythonCommand(
		test,
		"stage3/verdict",
		source,
		"test_regeneration.py",
		"Regeneration.test_upstream_regenerates",
	))
}

func verdictRegenerationSource(test *testing.T) []string {
	test.Helper()
	source := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if source == "" {
		test.Fatal("ADAMIC_TYPESCRIPT_SOURCE must name the pinned upstream TypeScript checkout")
	}
	source, absolutePathError := filepath.Abs(source)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return []string{"ADAMIC_TYPESCRIPT_SOURCE=" + source}
}

func TestScannerScratchRunnerPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/drivers/scanner", "test_scratch_runner")
}

// any-returns' known-answer fixture is a script, not a unittest suite: it inspects a three-callee fixture with stock
// TypeScript, whose typescript and @types/node are stage3/api's install, and asserts its own lib-to-tsc mutant is
// caught. Run without --evidence it writes nothing into the tree (#mpesmv7).
func TestAnyReturnsFixture(test *testing.T) {
	test.Parallel()
	runPythonCommand(
		test,
		"stage3/census/any-returns",
		[]string{"NODE_PATH=" + filepath.Join(repositoryRoot(test), "stage3/api/node_modules")},
		"test_fixture.py",
	)
}

func TestCensusPairPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/census/pair", "test_pair")
}

func TestFirstStopsDiffPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/census/firststops", "test_fsdiff")
}

func TestFirstStopsVsFirstLinkPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/census/firststops", "test_vsfirstlink")
}

func TestWaveCensusPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/census/wave", "test_wave")
}

func TestFirstLinkReportPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/firstlink", "test_report")
}

// The census replay's entry reach keeps the entry first, read from its source (#4ft3dyf). The replay's integration
// suite builds the census products and isn't wrapped yet (#pn630c6).
func TestReplayOrderPython(test *testing.T) {
	test.Parallel()
	runPython(test, "stage3/census/latent/replay", "test_replay_order")
}

// runPython runs modules' unittest suites from directory, with a stage3 cache of the test's own, and fails with
// unittest's output when any of them fails.
func runPython(test *testing.T, directory string, modules ...string) {
	test.Helper()
	// Select by wrapper name while retaining the module literal for the file census.
	selected := modules
	if directory == "stage3" && len(modules) == 1 && modules[0] == "test_apply" {
		selected = applyPythonGroups[test.Name()]
		if len(selected) == 0 {
			test.Fatalf("apply wrapper %s has no test names", test.Name())
		}
	}
	if directory == "stage3/lane" && len(modules) == 1 && modules[0] == "test_generate_api" {
		selected = generateApiPythonGroups[test.Name()]
		if len(selected) == 0 {
			test.Fatal("generator wrapper has no test names")
		}
	}

	runPythonCommand(test, directory, nil, append([]string{"-m", "unittest"}, selected...)...)
}

func pythonUnitBudget(directory string) time.Duration {
	if directory == "stage3/verdict" {
		return 30 * time.Second
	}
	return 55 * time.Second
}

func pythonUnitContext(directory string) (context.Context, context.CancelFunc, time.Duration) {
	limit := pythonUnitBudget(directory)
	timeoutContext, cancel := context.WithTimeout(context.Background(), limit)
	return timeoutContext, cancel, limit
}

func TestPythonUnitBudget(test *testing.T) {
	test.Parallel()
	for directory, want := range map[string]time.Duration{
		"stage3/verdict": 30 * time.Second,
		"stage3/lane":    55 * time.Second,
	} {
		test.Run(directory, func(test *testing.T) {
			test.Parallel()
			synctest.Test(test, func(test *testing.T) {
				start := time.Now()
				budgetContext, cancel, limit := pythonUnitContext(directory)
				defer cancel()

				<-budgetContext.Done()
				elapsed := time.Since(start)
				// Timing assertion: inside synctest's bubble the clock is fake and moves only when every goroutine
				// waits, so elapsed is exactly the budget however loaded the machine is.
				if limit != want || elapsed != want || budgetContext.Err() != context.DeadlineExceeded {
					test.Fatalf(
						"unit budget %s, context expired after %s with %v; want %s and context deadline exceeded",
						limit,
						elapsed,
						budgetContext.Err(),
						want,
					)
				}
				test.Logf("unit budget %s, context expired after %s with %v", limit, elapsed, budgetContext.Err())
			})
		})
	}
}

// The test clock advances after runPythonCommand creates its context and
// before capture begins. The expired context keeps the command from starting.
type expiredPythonUnit struct {
	testing.TB
	diagnostics   chan string
	contextBudget time.Duration
}

func (unit *expiredPythonUnit) observePythonUnitContext(callerContext context.Context) {
	if deadline, ok := callerContext.Deadline(); ok {
		unit.contextBudget = time.Until(deadline)
	}
	if unit.contextBudget != 30*time.Second {
		runtime.Goexit()
	}
}

func (unit expiredPythonUnit) TempDir() string {
	time.Sleep(30*time.Second + time.Nanosecond)
	return unit.TB.TempDir()
}

func (unit expiredPythonUnit) Fatalf(format string, arguments ...any) {
	unit.diagnostics <- fmt.Sprintf(format, arguments...)
	runtime.Goexit()
}

func TestRunPythonCommandVerdictBudget(test *testing.T) {
	test.Parallel()
	synctest.Test(test, func(test *testing.T) {
		unit := expiredPythonUnit{TB: test, diagnostics: make(chan string, 1)}
		done := make(chan struct{})
		go func() {
			defer close(done)
			runPythonCommand(&unit, "stage3/verdict", nil, "-c", "raise AssertionError('expired command started')")
		}()
		<-done
		if unit.contextBudget != 30*time.Second {
			test.Fatalf("wrapper context deadline is %s from creation, want 30s", unit.contextBudget)
		}
		test.Logf("wrapper context deadline is %s from creation", unit.contextBudget)
		select {
		case report := <-unit.diagnostics:
			const want = "exceeded its 30s unit budget: context deadline exceeded"
			if !strings.Contains(report, want) || pythonUnitBudget("stage3/verdict") != 30*time.Second {
				test.Fatalf("want %q, got %q", want, report)
			}
			test.Log(strings.TrimSpace(report))
		default:
			test.Fatal("expired wrapper returned without a budget diagnostic")
		}
	})
}

// runPythonCommand runs python3 with arguments from directory, environment added to the toolchain's, and fails with
// its output when it fails.
func runPythonCommand(test testing.TB, directory string, environment []string, arguments ...string) []byte {
	test.Helper()
	root := repositoryRoot(test)
	budgetContext, cancel, limit := pythonUnitContext(directory)
	defer cancel()
	if observer, ok := test.(interface{ observePythonUnitContext(context.Context) }); ok {
		observer.observePythonUnitContext(budgetContext)
	}
	// -E and -S keep python off the box's `PYTHON*` settings and site directories, as the adapted tree's build runs it.
	command := boundedPython(
		budgetContext,
		filepath.Join(root, directory),
		append([]string{"-E", "-S", "-B"}, arguments...)...,
	)
	// -B is this python's; the suites' own python children read `PYTHONDONTWRITEBYTECODE`, so none writes a
	// __pycache__ into the tree (stage3/oracle's, on Cloud, before).
	command.Env = append(command.Env, "STAGE3_CACHE="+test.TempDir(), "PYTHONDONTWRITEBYTECODE=1")
	// Ordinary apply clones the pinned TypeScript from the gate input, which the toolchain's environment doesn't carry.
	if source, ok := os.LookupEnv("ADAMIC_TYPESCRIPT_SOURCE"); ok {
		command.Env = append(command.Env, "ADAMIC_TYPESCRIPT_SOURCE="+source)
	}
	command.Env = append(command.Env, environment...)
	output, capturePythonCommandError := capturePythonCommand(budgetContext, command)
	if budgetContext.Err() != nil {
		test.Fatalf(
			"%s in %s exceeded its %s unit budget: %v\n%s",
			command,
			directory,
			limit,
			budgetContext.Err(),
			output,
		)
	}
	if capturePythonCommandError != nil {
		test.Fatalf("%s in %s: %v\n%s", command, directory, capturePythonCommandError, output)
	}
	return output
}

// Capture the streams within the same deadline as the command and its descendants.
func capturePythonCommand(callerContext context.Context, command *exec.Cmd) ([]byte, error) {
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	return append(stdout, stderr...), captureError
}

func TestPythonWrapperDeadlineWithInheritedStderr(test *testing.T) {
	test.Parallel()
	const marker = "child inherited stderr"
	timeoutContext, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	command := exec.CommandContext(
		timeoutContext,
		"sh",
		"-c",
		`(printf '%s\n' "$1" >&2; exec sleep 4) & wait`,
		"stderr-holder",
		marker,
	)
	start := time.Now()
	output, capturePythonCommandError := capturePythonCommand(timeoutContext, command)
	elapsed := time.Since(start)
	if capturePythonCommandError == nil ||
		timeoutContext.Err() != context.DeadlineExceeded ||
		!strings.Contains(string(output), marker) {
		test.Fatalf(
			"expected expired deadline and child stderr marker, got %v, %v, %q",
			capturePythonCommandError,
			timeoutContext.Err(),
			output,
		)
	}
	// Timing assertion: the claim is that capture stops at the 500 ms deadline rather than wait out the descendant's
	// 4 s sleep, and 2 s keeps those apart on a loaded machine, where a capture that waits still takes the full 4 s.
	if elapsed >= 2*time.Second {
		test.Fatalf("500ms deadline took %s while descendant held stderr: %s", elapsed, output)
	}
	test.Logf("500ms deadline returned in %s with %q", elapsed, strings.TrimSpace(string(output)))
}
