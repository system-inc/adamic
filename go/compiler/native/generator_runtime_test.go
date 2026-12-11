package native

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/bounded_run"
)

// generatorLeaked reads the counts line a counted build writes last to stderr (count.c): empty when
// every allocation was freed. leak_check.Unbalanced says the same, but leak_check imports native.
func generatorLeaked(stderr string) string {
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	var allocations int
	var frees int
	var retains int
	var releases int
	var peak int
	var regions int
	if _, scanError := fmt.Sscanf(
		lines[len(lines)-1],
		"adamic: counts: allocations %d frees %d retains %d releases %d peak %d regions %d",
		&allocations,
		&frees,
		&retains,
		&releases,
		&peak,
		&regions,
	); scanError != nil {
		return "no counts line: " + scanError.Error()
	}
	if allocations != frees+regions {
		return fmt.Sprintf(
			"heap values leaked: %d (allocations %d, frees %d)",
			allocations-frees-regions,
			allocations,
			frees,
		)
	}
	return ""
}

// generatorMutantRuntime is control, the control's archive, copied into directory with only its generator.o replaced by
// one compiled from files, whose generator.c alone differs from the control's (generatorAloneChanged). Through
// native_runtime.CachedRuntime a mutant compiled all 76 of the runtime's sources again for a one-file edit
// (TestGeneratorRuntimeInitialize took 42 to 51 s cold on a quiet 4-CPU box, 157 clang calls); now it compiles one
// (#xxhbdqb). The object is native_runtime.CompileRuntime's own, handed the runtime's headers and generator.c alone, so
// it has the control's flags, prefix maps and tool maps, against the adamic.h native_runtime.CompileRuntime writes with
// the same feature defines at its top, compiled from inside a directory laid out as the control's. Each runtime .c is
// one object and nothing else (no `LTO`, no unity build, no header generated from a .c), so no other member reads
// generator.c's text. The archive sits beside those headers, which buildHarnessWithLibrary's -I reads beside it.
// generatorReplacementHolds proves this path builds, from the control's files, the control's own generator.o.
func generatorMutantRuntime(
	directory string,
	files []native_runtime.RuntimeFile,
	flags []string,
	compiler, control string,
) (string, error) {
	var kept []native_runtime.RuntimeFile
	for _, file := range files {
		if file.Name == "generator.c" || !strings.HasSuffix(file.Name, ".c") {
			kept = append(kept, file)
		}
	}
	jobserver, defaultJobserverError := native_runtime.DefaultJobserver()
	if defaultJobserverError != nil {
		return "", defaultJobserverError
	}
	if compileRuntimeError := native_runtime.CompileRuntime(
		kept,
		flags,
		compiler,
		directory,
		1,
		jobserver,
		"",
	); compileRuntimeError != nil {
		return "", compileRuntimeError
	}
	// native_runtime.CompileRuntime archived generator.o alone as runtime.a there; the control's whole archive takes
	// its place.
	library := filepath.Join(directory, "runtime.a")
	contents, readError := os.ReadFile(control)
	if readError != nil {
		return "", readError
	}
	if writeError := os.WriteFile(library, contents, 0o644); writeError != nil {
		return "", writeError
	}
	before, generatorArchiveMembersError := generatorArchiveMembers(compiler, library)
	if generatorArchiveMembersError != nil {
		return "", generatorArchiveMembersError
	}
	if !slices.Contains(before, "generator.o") {
		return "", fmt.Errorf("the control's archive %s holds no generator.o to replace: %q", control, before)
	}
	// r replaces the member named as the object is, generator.o as native_runtime.CompileRuntime names it, where it
	// sits; s writes the symbol index again, which Apple's ar would otherwise leave naming the control's object.
	// ZERO_AR_DATE as native_runtime.CompileRuntime archives.
	archive := toolchain.Command(
		native_runtime.ArchiverName(compiler),
		"rs",
		library,
		filepath.Join(directory, "generator.o"),
	)
	archive.Env = append(archive.Env, "ZERO_AR_DATE=1")
	if output, combinedOutputError := archive.CombinedOutput(); combinedOutputError != nil {
		return "", fmt.Errorf("replacing generator.o in %s: %w\n%s", library, combinedOutputError, output)
	}
	// A member added beside the control's generator.o rather than over it would link two generators.
	after, generatorArchiveMembersError := generatorArchiveMembers(compiler, library)
	if generatorArchiveMembersError != nil {
		return "", generatorArchiveMembersError
	}
	if !slices.Equal(before, after) {
		return "", fmt.Errorf(
			"replacing generator.o changed %s's members:\nbefore %q\nafter  %q",
			library,
			before,
			after,
		)
	}
	return library, nil
}

// generatorAloneChanged says whether mutated is control with generator.c's text alone changed, every other file the
// same name and bytes: the one edit a replaced generator.o carries. A header reaches every unit that includes it, so a
// mutant that edits one takes the whole build.
func generatorAloneChanged(control, mutated []native_runtime.RuntimeFile) bool {
	if len(control) != len(mutated) {
		return false
	}
	for index := range control {
		if control[index].Name != mutated[index].Name {
			return false
		}
		if control[index].Name != "generator.c" && !bytes.Equal(control[index].Contents, mutated[index].Contents) {
			return false
		}
	}
	return true
}

// generatorReplacement is generatorReplacementHolds' answer, asked once a process: every guard reads the same inputs
// (native_runtime.RuntimeInputs with the same options and feature flag), so one answer holds for all of them. It is an
// error, never a t.Fatal inside the once, so a failure reaches every guard rather than only the first.
var generatorReplacement struct {
	once       sync.Once
	holdsError error
}

// generatorReplacementHolds builds the control through the mutants' replace path, from the control's own files, and
// holds it to the cached control: the same members, and a generator.o byte for byte the cached archive's, as the
// archiver prints each. So the shortcut builds what the whole build does, and a mutant differs from its control in its
// text alone. Members are compared whole, never stripped, so an object compiled with another feature set's adamic.h
// (its line numbers moved) is a mismatch here.
func generatorReplacementHolds(files []native_runtime.RuntimeFile, flags []string, compiler, control string) error {
	directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-generator-replacement-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// Ignored: it holds only this check's archive, so one left behind costs temporary disk, never a verdict.
	defer os.RemoveAll(directory)
	library, generatorMutantRuntimeError := generatorMutantRuntime(directory, files, flags, compiler, control)
	if generatorMutantRuntimeError != nil {
		return generatorMutantRuntimeError
	}
	cachedMembers, generatorArchiveMembersError := generatorArchiveMembers(compiler, control)
	if generatorArchiveMembersError != nil {
		return generatorArchiveMembersError
	}
	replacedMembers, generatorArchiveMembersError := generatorArchiveMembers(compiler, library)
	if generatorArchiveMembersError != nil {
		return generatorArchiveMembersError
	}
	if !slices.Equal(cachedMembers, replacedMembers) {
		return fmt.Errorf(
			"the replace path's archive %s holds %q, the cached control %s holds %q",
			library,
			replacedMembers,
			control,
			cachedMembers,
		)
	}
	cached, generatorArchiveMemberError := generatorArchiveMember(compiler, control, "generator.o")
	if generatorArchiveMemberError != nil {
		return generatorArchiveMemberError
	}
	replaced, generatorArchiveMemberError := generatorArchiveMember(compiler, library, "generator.o")
	if generatorArchiveMemberError != nil {
		return generatorArchiveMemberError
	}
	if !bytes.Equal(cached, replaced) {
		return fmt.Errorf(
			"the replace path's generator.o in %s (%d bytes, sha256 %x) isn't the cached control's in %s (%d bytes, sha256 %x)",
			library,
			len(replaced),
			sha256.Sum256(replaced),
			control,
			len(cached),
			sha256.Sum256(cached),
		)
	}
	return nil
}

// generatorArchiveMembers are the names of library's members as its archiver lists them, sorted.
func generatorArchiveMembers(compiler, library string) ([]string, error) {
	output, generatorArchiverError := generatorArchiver(compiler, "t", library)
	if generatorArchiverError != nil {
		return nil, generatorArchiverError
	}
	members := strings.Split(strings.TrimSpace(string(output)), "\n")
	slices.Sort(members)
	return members, nil
}

// generatorArchiveMember is the bytes of library's member named member, as its archiver prints them.
func generatorArchiveMember(compiler, library, member string) ([]byte, error) {
	return generatorArchiver(compiler, "p", library, member)
}

// generatorArchiver runs the archiver native_runtime.CompileRuntime archives with (native_runtime.ArchiverName) on
// library with operation, for what it writes to standard output, its standard error kept apart so a warning is never
// read as a member.
func generatorArchiver(compiler, operation, library string, members ...string) ([]byte, error) {
	command := toolchain.Command(
		native_runtime.ArchiverName(compiler),
		append([]string{operation, library}, members...)...,
	)
	var stderr strings.Builder
	command.Stderr = &stderr
	output, outputError := command.Output()
	if outputError != nil {
		return nil, fmt.Errorf(
			"%s %s %s: %w\n%s",
			native_runtime.ArchiverName(compiler),
			operation,
			library,
			outputError,
			stderr.String(),
		)
	}
	return output, nil
}

// modePanics is what each mode that reaches a compiler-bug stop must panic with. A call into a
// running generator names the generator and the verb it was called with; a hand-driven next() names
// its site and what it was handed.
var modePanics = map[string]string{
	"reentrant":  "adamic: panic: compiler bug: reentering resumed while running",
	"returning":  "adamic: panic: compiler bug: returning returned while running",
	"next_other": "adamic: panic: compiler bug: the hand-driven next() at harness.ts:3:9 steps a value that is neither a generator nor a collection's iterator",
	"next_null":  "adamic: panic: compiler bug: the hand-driven next() at harness.ts:3:9 steps a value that is neither a generator nor a collection's iterator",
	"next_kind":  "adamic: panic: compiler bug: the hand-driven next() at harness.ts:3:9 steps a generator whose yields no result holds",
}

// generatorRuntimeGuard runs one mode of the hand-written generator harness, a stand-in for what the
// emitter will write, against the runtime with no compiler lowering. The build is both sanitized and
// counted, so a use after free fails under ASan and a leak fails the counts on every platform, Darwin
// included, where LeakSanitizer doesn't run. A non-empty old makes a second run with that exact text
// of generator.c replaced, which must fail with diagnostic.
func generatorRuntimeGuard(test *testing.T, mode, want, old, replacement, diagnostic string) {
	test.Helper()
	files, flags, compiler, version, runtimeInputsError := native_runtime.RuntimeInputs(
		"",
		native_runtime.Options{Sanitize: true, Count: true},
		[]string{"-DADAMIC_CANONICAL_CLOSURES=1"},
	)
	if runtimeInputsError != nil {
		test.Fatal(runtimeInputsError)
	}
	cache, cacheDirectoryError := native_runtime.CacheDirectory("generator-runtime")
	if cacheDirectoryError != nil {
		test.Fatal(cacheDirectoryError)
	}
	source, readError := os.ReadFile("testdata/generator/runtime.c")
	if readError != nil {
		test.Fatal(readError)
	}
	mutants := []bool{false}
	if old != "" {
		mutants = append(mutants, true)
	}
	// The control runs first, so its archive and files are here when the mutant's are made from them. The files are
	// copied before the mutant edits them; an edit gives generator.c new contents, never writing over the old.
	var control string
	controlFiles := slices.Clone(files)
	for _, mutant := range mutants {
		if mutant {
			found := false
			for index := range files {
				if files[index].Name != "generator.c" {
					continue
				}
				text := string(files[index].Contents)
				if strings.Count(text, old) != 1 {
					test.Fatalf("mutant seam %q appears %d times", old, strings.Count(text, old))
				}
				files[index].Contents = []byte(strings.Replace(text, old, replacement, 1))
				found = true
			}
			if !found {
				test.Fatal("missing runtime file generator.c")
			}
		}
		var library string
		switch {
		case !mutant:
			var cachedRuntimeError error
			control, cachedRuntimeError = native_runtime.CachedRuntime(
				files,
				flags,
				compiler,
				version,
				cache,
				os.Stderr,
			)
			if cachedRuntimeError != nil {
				test.Fatal(cachedRuntimeError)
			}
			library = control
			generatorReplacement.once.Do(func() {
				generatorReplacement.holdsError = generatorReplacementHolds(files, flags, compiler, control)
			})
			if generatorReplacement.holdsError != nil {
				test.Fatalf(
					"a mutant's replaced generator.o isn't the whole build's: %v",
					generatorReplacement.holdsError,
				)
			}
		case generatorAloneChanged(controlFiles, files):
			var generatorMutantRuntimeError error
			library, generatorMutantRuntimeError = generatorMutantRuntime(
				test.TempDir(),
				files,
				flags,
				compiler,
				control,
			)
			if generatorMutantRuntimeError != nil {
				test.Fatal(generatorMutantRuntimeError)
			}
		default:
			var cachedRuntimeError error
			library, cachedRuntimeError = native_runtime.CachedRuntime(
				files,
				flags,
				compiler,
				version,
				cache,
				os.Stderr,
			)
			if cachedRuntimeError != nil {
				test.Fatal(cachedRuntimeError)
			}
		}
		binary := buildHarnessWithLibrary(test, string(source), flags, compiler, library)
		command, release := bounded_run.Command(5*time.Second, binary, mode)
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=0:halt_on_error=1")
		var stdout strings.Builder
		var stderr strings.Builder
		command.Stdout, command.Stderr = &stdout, &stderr
		runError := command.Run()
		release()
		exit := 0
		if command.ProcessState != nil {
			exit = command.ProcessState.ExitCode()
		}
		output := stdout.String() + stderr.String()
		if mutant {
			leaked := generatorLeaked(stderr.String())
			if (runError == nil && leaked == "") || !strings.Contains(output+leaked, diagnostic) {
				test.Fatalf("mutant survived or failed for another reason: %v %s\n%s", runError, leaked, output)
			}
			test.Logf("%s mutant caught by %s: %s", mode, diagnostic, firstSanitizerLine(output))
			continue
		}
		if panic, panics := modePanics[mode]; panics {
			if exit != 70 || !strings.Contains(stderr.String(), panic) {
				test.Fatalf("%s: %v\n%s", mode, runError, output)
			}
			continue
		}
		if runError != nil || stdout.String() != want {
			test.Fatalf("control: %v\nwant stdout %q\n%s", runError, want, output)
		}
		if leaked := generatorLeaked(stderr.String()); leaked != "" {
			test.Fatalf("control: %s\n%s", leaked, output)
		}
	}
}

func TestGeneratorRuntimeComplete(test *testing.T) {
	test.Parallel()
	// finish must set what it released to `NULL`, or the drop after completion releases it again.
	generatorRuntimeGuard(
		test,
		"complete",
		"1\n3\n2\n",
		"cell->value.reference = NULL;\n            adamic_release(owned);",
		"adamic_release(owned);",
		"heap-use-after-free",
	)
}

func TestGeneratorRuntimeDropStart(test *testing.T) {
	test.Parallel()
	// A generator never started still owns its parameters.
	generatorRuntimeGuard(
		test,
		"drop_start",
		"",
		"drop(generator->cells[index].value.reference);",
		"(void)drop;",
		"heap values leaked",
	)
}

func TestGeneratorRuntimeDropSuspended(test *testing.T) {
	test.Parallel()
	// Dropped at a yield, the walk frees every live cell.
	generatorRuntimeGuard(
		test,
		"drop_suspended",
		"1\n",
		"drop(generator->cells[index].value.reference);",
		"(void)drop;",
		"heap values leaked",
	)
}

func TestGeneratorRuntimeReturn(test *testing.T) {
	test.Parallel()
	// The finish return runs, retained around it since q3, taken out whole.
	generatorRuntimeGuard(
		test,
		"return",
		"1\n",
		"adamic_retain(generator);\n            adamic_generator_finish(generator);\n            adamic_release(generator);\n            break;",
		"break;",
		"Assertion",
	)
}

func TestGeneratorRuntimeKill(test *testing.T) {
	test.Parallel()
	// A killed cell left pointing at what it released is released again by the drop walk.
	generatorRuntimeGuard(
		test,
		"kill",
		"1\n",
		"cell->value.reference = NULL;\n        adamic_release(held);",
		"adamic_release(held);",
		"heap-use-after-free",
	)
}

func TestGeneratorRuntimeBorrowed(test *testing.T) {
	test.Parallel()
	// A borrowed alias is never the generator's to drop.
	generatorRuntimeGuard(
		test,
		"borrowed",
		"7\n7\n",
		"if (generator->cells[index].references && generator->cells[index].value.reference != NULL) {",
		"if (generator->cells[index].value.reference != NULL) {",
		"heap-use-after-free",
	)
}

func TestGeneratorRuntimeThrow(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(test, "throw", "5\nError: 6\n", "", "", "")
}

// finish owns an error still set when it runs. Mutant: finish forgets it, and the count leaks.
func TestGeneratorRuntimeFinishError(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"finish_error",
		"",
		"generator->error = NULL;\n        adamic_release(error);",
		"generator->error = NULL;\n        (void)error;",
		"heap values leaked",
	)
}

// The drop walk drops an error it finds. Mutant: the walk skips error, and the count leaks.
func TestGeneratorRuntimeDropError(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"drop_error",
		"1\n",
		"if (generator->error != NULL) { drop(generator->error); }",
		"(void)0;",
		"heap values leaked",
	)
}

// A nested generator's carrier, the closure its entry retains into self (Memory's ruling on #qk8rztp
// S3a): finish lets go of it and leaves self `NULL`, so a done generator stops pinning its parent's
// cells, and the harness asserts it `NULL` after the last step. Mutant: finish forgets self's release,
// and the count leaks the closure at completion. (A finish that skips self whole, leaving it set, is
// the assert's: the drop walk would let go of it when the done frame goes, so only the parent's cells
// held for as long as a done frame lives would show it.)
func TestGeneratorRuntimeFinishSelf(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"self_finish",
		"1\n3\n2\n",
		"generator->self = NULL;\n        adamic_release(self);",
		"generator->self = NULL;\n        (void)self;",
		"heap values leaked",
	)
}

// The drop walk lets go of the carrier at every state: a nested generator dropped before its first
// step releases it with its parameters. Mutant: the walk skips self, and the count leaks.
func TestGeneratorRuntimeDropSelf(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"self_drop_start",
		"",
		"if (generator->self != NULL) { drop(generator->self); }",
		"(void)0;",
		"heap values leaked",
	)
}

func TestGeneratorRuntimeReentrant(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(test, "reentrant", "", "", "", "")
}

// return() on a running generator names return (Diagnostics' should 6 on #qk8rztp). Mutant, run by
// hand on generator.c: the return arm's word put back to "resumed"; this mode goes red on the text.
func TestGeneratorRuntimeReturnWhileRunning(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(test, "returning", "", "", "", "")
}

// A view's dispatch handed `NULL` answers "not a generator", and adamic_collection_iterator_is answers
// the same, so the dispatch reaches its loud default naming the site (Memory's should on #qk8rztp
// S2c-1 commit 3). Mutant: the `NULL` test dropped, and the read faults under ASan.
func TestGeneratorRuntimeIsNull(test *testing.T) {
	test.Parallel()
	// The harness's undefined-behavior sanitizer stops the mutant's read of a `NULL` heap header
	// before it can fault, so the mutant is caught in its words, not as a segmentation fault (Loom's
	// red on chg_rkwdewter).
	generatorRuntimeGuard(
		test,
		"is",
		"0 0 1\n",
		"return value != NULL && ((const adamic_heap *)value)->kind == adamic_kind_generator;",
		"return ((const adamic_heap *)value)->kind == adamic_kind_generator;",
		"member access within null pointer",
	)
}

func TestGeneratorRuntimeInitialize(test *testing.T) {
	test.Parallel()
	// Each cell starts empty and owned by the generator, and the initializer is the only thing that
	// makes it so: _new has no zero fill, since the initializer writes every cell whole.
	generatorRuntimeGuard(
		test,
		"drop_start",
		"",
		"adamic_environment_initialize_cells(&generator->heap, generator->cells, count);",
		"(void)0;",
		"Assertion",
	)
}

// A hand-driven next() through a view a generator feeds (adamic_iterator_next, #qk8rztp S2c-2b), held
// to Memory's ownership contract on #qk8rztp before any compiler code calls it. Each row is a twin of
// one of her pins, and its mutant is one exact text of generator.c.

// P1's twin: a string generator run to done, each result owning the value moved into it. M1: the arm
// retains the yielded value as well, and every string outlives its result in the counts.
func TestGeneratorRuntimeNextStrings(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"next_strings",
		"1\n2\n",
		"    return adamic_iterator_result(kind, present, yielded, tag);",
		"    if (present) { adamic_retain(yielded.reference); }\n    return adamic_iterator_result(kind, present, yielded, tag);",
		"heap values leaked",
	)
}

// P2's twin: one step, its value read, then the result and the suspended frame dropped. M2: the arm
// treats the value as borrowed and releases it after the build, so the result holds a freed string.
func TestGeneratorRuntimeNextDrop(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"next_drop",
		"1\n",
		"    return adamic_iterator_result(kind, present, yielded, tag);",
		"    adamic_object *built = adamic_iterator_result(kind, present, yielded, tag);\n    adamic_release(yielded.reference);\n    return built;",
		"heap-use-after-free",
	)
}

// P3's twin: the body throws on the second step, the arm returns `NULL` and builds nothing, and next()
// after the throw answers done. M3: the builder runs before the throw test, and its result leaks.
func TestGeneratorRuntimeNextThrow(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"next_throw",
		"5\nError: 6\n",
		"            return NULL;\n        }\n        return generator_result(",
		"            (void)generator_result(generator, kind, element_type, yielded);\n            return NULL;\n        }\n        return generator_result(",
		"heap values leaked",
	)
}

// P4: a number generator stepped to done and once more reads its value present, then absent twice,
// and the done result's keys are value,done, in the order #7nw4kgj gave the shared shapes. M4: done
// passes the frame's zero through as present, and the harness's presence assertion stops it.
func TestGeneratorRuntimeNextDone(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(
		test,
		"next_done",
		"1 10\n0\n0\nvalue,done\n",
		"bool present = !adamic_generator_done(generator);",
		"bool present = true;",
		"Assertion",
	)
}

// P4's boolean row: a boolean generator stepped past done reads its value undefined, under the
// MaybeBoolean byte the builder writes (Memory's ruling on #ak92fcp), and present it reads true under
// Boolean. M6, run by h3-proof.sh on map_set.c, outside this guard's one file: the builder's boolean
// arm skipped, so the slot keeps the absent maybe-number word, main's bytes, whose low byte reads true.
func TestGeneratorRuntimeNextDoneBoolean(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(test, "next_done_boolean", "true 2\nundefined 9\nundefined 9\n", "", "", "")
}

// A collection's iterator steps through the same entry by its own next, and its results are its own.
func TestGeneratorRuntimeNextCollection(test *testing.T) {
	test.Parallel()
	generatorRuntimeGuard(test, "next_collection", "7\n8\n", "", "", "")
}

// The loud default: a value the proof should have ruled out, a string or `NULL`, panics naming the site,
// never a fault, and a yield off the allowlist panics before any step.
func TestGeneratorRuntimeNextLoudDefault(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"next_other", "next_null", "next_kind"} {
		test.Run(mode, func(test *testing.T) {
			test.Parallel()
			generatorRuntimeGuard(test, mode, "", "", "", "")
		})
	}
}
