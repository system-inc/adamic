package native

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/native_runtime"
)

func parallelHarness(test *testing.T, file string, options native_runtime.Options) string {
	test.Helper()
	source, readError := os.ReadFile(filepath.Join("testdata", "parallel", file))
	if readError != nil {
		test.Fatal(readError)
	}
	source = []byte(parallelSource(string(source)))
	if goruntime.GOOS == "darwin" && !options.Sanitize && !options.ThreadSanitize && !options.Count {
		return buildWithFlags(test, string(source), append(native_runtime.Flags(options), "-DADAMIC_MALLOC"))
	}
	name := "harness"
	if options.ThreadSanitize {
		name += "-tsan"
	}
	binary := filepath.Join(test.TempDir(), name)
	if buildError := Build(string(source), binary, options); buildError != nil {
		test.Fatal(buildError)
	}
	return binary
}

func parallelRun(test *testing.T, binary string, threads string, arguments ...string) (string, string) {
	test.Helper()
	runs := 1
	if strings.HasSuffix(binary, "-tsan") {
		runs = 3
	}
	var firstOut string
	var firstError string
	started := time.Now()
	for attempt := 0; attempt < runs; attempt++ {
		timeoutContext, cancel := context.WithTimeout(context.Background(), time.Minute)
		command := exec.CommandContext(timeoutContext, binary, arguments...)
		command.Env = parallelEnvironment(threads, true)
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		runError := command.Run()
		cancel()
		if runError != nil {
			test.Fatalf(
				"threads=%s attempt=%d: %v\n%s\n%s",
				threads,
				attempt+1,
				runError,
				stdout.String(),
				stderr.String(),
			)
		}
		if strings.Contains(stderr.String(), "WARNING: ThreadSanitizer") ||
			strings.Contains(stderr.String(), "ERROR:") {
			test.Fatal(stderr.String())
		}
		for _, line := range strings.Split(stderr.String(), "\n") {
			if !strings.HasPrefix(line, "adamic: counts:") {
				continue
			}
			var allocations uint64
			var frees uint64
			var retains uint64
			var releases uint64
			var peak uint64
			var regions uint64
			parsed, scanError := fmt.Sscanf(
				line,
				"adamic: counts: allocations %d frees %d retains %d releases %d peak %d regions %d",
				&allocations,
				&frees,
				&retains,
				&releases,
				&peak,
				&regions,
			)
			if scanError != nil || parsed != 6 || allocations != frees+regions {
				test.Fatalf("unbalanced counted parallel harness: %s", line)
			}
		}
		if attempt == 0 {
			firstOut, firstError = stdout.String(), stderr.String()
		} else if firstOut != stdout.String() || firstError != stderr.String() {
			test.Fatal("repeated race fixture changed its output")
		}
	}
	test.Logf("harness threads=%s arguments=%v runs=%d elapsed=%s", threads, arguments, runs, time.Since(started))
	return firstOut, firstError
}

func parallelBuilds(test *testing.T) []struct {
	name    string
	options native_runtime.Options
} {
	builds := []struct {
		name    string
		options native_runtime.Options
	}{
		{"asan", native_runtime.Options{Sanitize: true}},
		{"asan_slabs", native_runtime.Options{Sanitize: true, Slabs: true}},
		{"count", native_runtime.Options{Count: true}},
		{"release", native_runtime.Options{}},
	}
	if parallelTSan(test) {
		builds = append(builds, struct {
			name    string
			options native_runtime.Options
		}{"tsan", native_runtime.Options{ThreadSanitize: true}})
	}
	return builds
}

func TestParallelMemory(test *testing.T) {
	test.Parallel()
	for _, build := range parallelBuilds(test) {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			binary := parallelHarness(test, "memory.c", build.options)
			stdout, _ := parallelRun(test, binary, "4")
			parallelLeaks(test, binary, build.options, "4")
			if stdout != "memory clean\n" {
				test.Fatalf("got %q", stdout)
			}
		})
	}
}

// Four workers read one shared non-ASCII string through their own cursors, each offset checked against a
// walk made before sharing, and a thread's cursor for a freed index isn't taken for a new index at the
// same address (string_index.c, #zbjp7m2). The release build is the one that reuses the address (a
// sanitizer's quarantine or the counted build's bookkeeping may not), so the reuse half is held there
// and the readers' half everywhere. Mutants:
// shared_cursor_id (the id check dropped) aborts the release build at the reused address, and
// shared_cursor_write (a shared index's own cursor written) is a TSan race.
func TestParallelSharedCursor(test *testing.T) {
	test.Parallel()
	for _, build := range parallelBuilds(test) {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			binary := parallelHarness(test, "shared_cursor.c", build.options)
			stdout, _ := parallelRun(test, binary, "4")
			want := "shared cursors clean\n"
			if build.name != "release" {
				if stdout == "shared cursors clean, index address not reused\n" {
					return
				}
			}
			if stdout != want {
				test.Fatalf("got %q, want %q", stdout, want)
			}
		})
	}
}

// Two workers loop over one shared record's for...in keys at once, each list checked against the record's
// own-key order (record.c's adamic_record_for_in_keys, #1hp4ww2). Before sharing, two loops read the one
// list the record's table keeps; once shared, the table keeps none and every loop gets a list of its own,
// which the harness checks after the join. Mutant: for_in_keys_shared (the shared bypass dropped, so the
// workers fill and retain the table's list at once) is a TSan race.
func TestParallelForInKeys(test *testing.T) {
	test.Parallel()
	for _, build := range parallelBuilds(test) {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			binary := parallelHarness(test, "for_in_keys.c", build.options)
			stdout, _ := parallelRun(test, binary, "4")
			parallelLeaks(test, binary, build.options, "4")
			if stdout != "for-in keys clean\n" {
				test.Fatalf("got %q", stdout)
			}
		})
	}
}

// Each build keeps both worker counts together for the output equality assertion.
func parallelMapMode(test *testing.T, mode string, options native_runtime.Options) {
	test.Helper()
	binary := parallelHarness(test, "map.c", options)
	one, _ := parallelRun(test, binary, "1", mode)
	many, _ := parallelRun(test, binary, "4", mode)
	parallelLeaks(test, binary, options, "1", mode)
	parallelLeaks(test, binary, options, "4", mode)
	if one != many {
		test.Fatalf("one worker %q, four workers %q", one, many)
	}
}

func TestParallelWorkerPanic(test *testing.T) {
	test.Parallel()
	for _, build := range parallelBuilds(test) {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			binary := parallelHarness(test, "map.c", build.options)
			timeoutContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			command := exec.CommandContext(timeoutContext, binary, "panic")
			command.Env = parallelEnvironment("4", false)
			output, combinedOutputError := command.CombinedOutput()
			failure, ok := combinedOutputError.(*exec.ExitError)
			if !ok ||
				failure.ExitCode() != 70 ||
				strings.Count(string(output), "adamic: panic: worker panic\n") != 1 ||
				strings.Contains(string(output), "Sanitizer") ||
				!strings.HasPrefix(string(output), "before worker panic\n") {
				test.Fatalf("got %v\n%s", combinedOutputError, output)
			}
		})
	}
}

// Use the emitter's actual declaration in the memory harness, so its one-line hook is held by TSan.
func parallelSource(source string) string {
	emitter := &emitter{}
	name := emitter.cache()
	declaration := strings.ReplaceAll(emitter.declarations[0], name, "cache")
	return strings.ReplaceAll(source, "static _Thread_local adamic_slot_cache cache;", declaration)
}

func parallelCheckMutant(test *testing.T, name string) {
	mutants := []struct {
		name, file, old, changed, harness, mode, threads, want string
		race                                                   bool
	}{
		{
			"view_parent_units",
			"string_slice_impl.h",
			"if (slice != string) { slice->units = last - first + 1; }",
			"slice->units = last - first + 1;",
			"map.c",
			"strings",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"view_owner_count",
			"string_share.c",
			"size_t references = adamic_reference_count(&owner->heap);",
			"size_t references = owner->heap.references;",
			"map.c",
			"strings",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"ascii_character_write",
			"string_slice_impl.h",
			"return &characters[value];",
			"characters[value].units = 2; return &characters[value];",
			"string_views.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"skip_items_share",
			"parallel.c",
			"adamic_share(items);",
			"/* mutant: publication without preparation */",
			"map.c",
			"strings",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"lazy_cache",
			"string_index.c",
			"if (__atomic_compare_exchange_n(&((adamic_string *)string)->index, &expected, candidate,\n\t\tfalse, __ATOMIC_RELEASE, __ATOMIC_ACQUIRE)) { return candidate; }",
			"((adamic_string *)string)->index = candidate; return candidate;",
			"cache_race.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"fixture_shared_counter",
			"",
			"for (size_t i = 0; i < 256; i++) { adamic_retain(shared_text); }",
			"for (size_t i = 0; i < 256; i++) { shared_text->heap.references++; }",
			"memory.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"plain_shared_count",
			"heap.c",
			"__atomic_fetch_add(&heap->references, 1, __ATOMIC_RELAXED);",
			"heap->references++;",
			"memory.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"field_cache",
			"adamic.h",
			"static inline adamic_value *adamic_object_data_field(const adamic_object *object, const char *name, adamic_slot_cache *cache) {\n\tuint64_t packed = __atomic_load_n(&cache->packed, __ATOMIC_RELAXED)",
			"static inline adamic_value *adamic_object_data_field(const adamic_object *object, const char *name, adamic_slot_cache *cache) {\n\tuint64_t packed = cache->packed",
			"cache_pairs.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"remote_free",
			"heap.c",
			"remote_slot *node = malloc(sizeof *node);",
			"give_local(slot, each); return; remote_slot *node = malloc(sizeof *node);",
			"memory.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"result_order",
			"parallel.c",
			"scope->results->elements[index] = result;",
			"scope->results->elements[scope->items->length - 1 - index] = result;",
			"map.c",
			"numbers",
			"4",
			"index 0:",
			false,
		},
		{
			"reused_graph",
			"share.c",
			"if (visited(&pending, heap)) { continue; }",
			"if (shared || visited(&pending, heap)) { continue; }",
			"lifecycle.c",
			"",
			"4",
			"",
			false,
		},
		{
			"oversized_slot",
			"object.c",
			"uint64_t packed = index <= UINT16_MAX ? pointer | ((uint64_t)index << 48) : 0;",
			"uint64_t packed = pointer | ((uint64_t)index << 48);",
			"scaling.c",
			"",
			"4",
			"",
			false,
		},
		{
			"fixed_grain",
			"parallel.c",
			"return grain == 0 ? 1 : grain > 256 ? 256 : grain;",
			"return 256;",
			"scaling.c",
			"",
			"4",
			"",
			false,
		},
		{
			"eager_strings",
			"share.c",
			"if (!shared) {",
			"if (!shared && heap->kind == adamic_kind_string) { adamic_string_prepare_shared((adamic_string *)heap); } if (!shared) {",
			"scaling.c",
			"",
			"4",
			"",
			false,
		},
		{
			"shared_cursor_id",
			"string_index.c",
			"} else if (shared_cursor.index == index && shared_cursor.id == index->id) {",
			"} else if (shared_cursor.index == index) {",
			"shared_cursor.c",
			"",
			"4",
			"unit 1001: offset",
			false,
		},
		{
			"shared_cursor_write",
			"string_index.c",
			"\tif (index != NULL && !shared) {\n\t\tindex->cursor_unit = start;",
			"\tif (index != NULL) {\n\t\tindex->cursor_unit = start;",
			"shared_cursor.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
		{
			"one_worker",
			"parallel.c",
			"if (thread_count == 1) { return; }",
			"if (thread_count == 1) { thread_count = 2; }",
			"map.c",
			"numbers",
			"1",
			"",
			false,
		},
		{
			"for_in_keys_shared",
			"record.c",
			"if (adamic_is_shared(&record->heap) || adamic_is_shared(&map->heap) || adamic_graph_is(record) || adamic_graph_is(map)) {",
			"if (adamic_graph_is(record) || adamic_graph_is(map)) {",
			"for_in_keys.c",
			"",
			"4",
			"WARNING: ThreadSanitizer: data race",
			true,
		},
	}
	for _, mutant := range mutants {
		if mutant.name != name {
			continue
		}
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			if mutant.race && !parallelTSan(test) {
				test.Skip("TSan is unavailable on this platform; see capability probe")
			}
			directory := test.TempDir()
			files, readDirectoryError := fs.ReadDir(native_runtime.Sources, "c")
			if readDirectoryError != nil {
				test.Fatal(readDirectoryError)
			}
			for _, file := range files {
				contents, readFileError := fs.ReadFile(native_runtime.Sources, "c/"+file.Name())
				if readFileError != nil {
					test.Fatal(readFileError)
				}
				if mutant.harness == "cache_race.c" && file.Name() == "string_index.c" {
					contents = []byte(cacheBuilderGate(string(contents)))
				}
				if file.Name() == mutant.file {
					if strings.Count(string(contents), mutant.old) != 1 {
						test.Fatalf("mutant seam %q is not unique", mutant.old)
					}
					contents = []byte(strings.Replace(string(contents), mutant.old, mutant.changed, 1))
				}
				if writeError := os.WriteFile(
					filepath.Join(directory, file.Name()),
					contents,
					0o600,
				); writeError != nil {
					test.Fatal(writeError)
				}
			}
			source, readError := os.ReadFile(filepath.Join("testdata", "parallel", mutant.harness))
			if readError != nil {
				test.Fatal(readError)
			}
			source = []byte(parallelSource(string(source)))
			if mutant.file == "" {
				source = []byte(strings.Replace(string(source), mutant.old, mutant.changed, 1))
			}
			options := native_runtime.Options{ThreadSanitize: mutant.race}
			library, runtimeLibraryError := native_runtime.RuntimeLibrary(directory, options)
			if runtimeLibraryError != nil {
				test.Fatal(runtimeLibraryError)
			}
			path := filepath.Join(directory, "main.c")
			if writeError := os.WriteFile(path, source, 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			binary := filepath.Join(directory, "mutant")
			arguments := append(native_runtime.Flags(options), "-I", filepath.Dir(library), path, "-o", binary)
			arguments = append(arguments, native_runtime.RuntimeLinkFlags(library)...)
			arguments = append(arguments, "-lm")
			if output, combinedOutputError := exec.Command(
				"clang",
				arguments...,
			).CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("mutant must compile: %v\n%s", combinedOutputError, output)
			}
			attempts := 1
			if mutant.race {
				attempts = 3
			}
			for attempt := 0; attempt < attempts; attempt++ {
				timeoutContext, cancel := context.WithTimeout(context.Background(), time.Minute)

				runArguments := []string{}
				if mutant.mode != "" {
					runArguments = append(runArguments, mutant.mode)
				}
				command := exec.CommandContext(timeoutContext, binary, runArguments...)
				command.Env = parallelEnvironment(mutant.threads, false)
				started := time.Now()
				output, combinedOutputError := command.CombinedOutput()
				timedOut := timeoutContext.Err() != nil
				cancel()
				test.Logf("mutant attempt=%d elapsed=%s", attempt+1, time.Since(started))
				if combinedOutputError == nil || timedOut || !strings.Contains(string(output), mutant.want) {
					test.Fatalf("mutant not caught by %q: %v\n%s", mutant.want, combinedOutputError, output)
				}
				if mutant.name == "one_worker" {
					failure, ok := combinedOutputError.(*exec.ExitError)
					if !ok || failure.ExitCode() != -1 {
						test.Fatalf("want harness abort, got %v\n%s", combinedOutputError, output)
					}
				}
				report := "harness failure"
				if mutant.race {
					report = "TSan data race"
					for _, line := range strings.Split(string(output), "\n") {
						if strings.Contains(line, "SUMMARY: ThreadSanitizer:") {
							report = line
							break
						}
					}
				}
				test.Logf("%s caught: %s (%v)", mutant.name, report, combinedOutputError)
			}
		})
	}
}

func TestParallelLifecycle(test *testing.T) {
	test.Parallel()
	for _, build := range parallelBuilds(test) {
		test.Run(build.name, func(test *testing.T) {
			test.Parallel()
			binary := parallelHarness(test, "lifecycle.c", build.options)
			for _, threads := range []string{"1", "4"} {
				stdout, _ := parallelRun(test, binary, threads)
				parallelLeaks(test, binary, build.options, threads)
				if stdout != "lifecycle clean\n" {
					test.Fatalf("got %q", stdout)
				}
			}
		})
	}
}

// Linux uses LeakSanitizer; Darwin also checks the counted build with leaks.
func parallelEnvironment(threads string, leaks bool) []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "ADAMIC_THREADS=") ||
			strings.HasPrefix(entry, "ASAN_OPTIONS=") ||
			strings.HasPrefix(entry, "TSAN_OPTIONS=") ||
			strings.HasPrefix(entry, "ADAMIC_TSAN_PERTURB=") {
			continue
		}
		env = append(env, entry)
	}
	env = append(
		env,
		"ADAMIC_THREADS="+threads,
		"TSAN_OPTIONS=halt_on_error=1:history_size=4:report_atomic_races=1",
		"ADAMIC_TSAN_PERTURB=1",
	)
	if goruntime.GOOS == "linux" {
		value := "0"
		if leaks {
			value = "1"
		}
		env = append(env, "ASAN_OPTIONS=detect_leaks="+value)
	}
	return env
}

func parallelLeaks(
	test *testing.T,
	binary string,
	options native_runtime.Options,
	threads string,
	arguments ...string,
) {
	test.Helper()
	if goruntime.GOOS != "darwin" || (options.Sanitize || options.ThreadSanitize) {
		return
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	leaksArguments := append([]string{"--atExit", "--", binary}, arguments...)
	command := exec.CommandContext(timeoutContext, "leaks", leaksArguments...)
	command.Env = parallelEnvironment(threads, false)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("Darwin leaks, threads=%s: %v\n%s", threads, combinedOutputError, output)
	}
}

var parallelTSanProbe struct {
	sync.Once
	available bool
	reason    string
}

func parallelTSan(test *testing.T) bool {
	test.Helper()
	if goruntime.GOOS == "linux" {
		return true
	}
	if goruntime.GOOS != "darwin" {
		return false
	}
	parallelTSanProbe.Do(func() {
		directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-tsan-probe-")
		if temporaryDirectoryError != nil {
			parallelTSanProbe.reason = temporaryDirectoryError.Error()
			return
		}
		// Ignored: a probe directory left behind costs the temporary directory disk, never the probe's answer,
		// which is settled by then.
		defer os.RemoveAll(directory)
		source := filepath.Join(directory, "probe.c")
		binary := filepath.Join(directory, "probe")
		if writeError := os.WriteFile(source, []byte("int main(void) { return 0; }\n"), 0o600); writeError != nil {
			parallelTSanProbe.reason = writeError.Error()
			return
		}
		timeoutContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if output, combinedOutputError := exec.CommandContext(
			timeoutContext,
			"clang",
			"-fsanitize=thread",
			source,
			"-o",
			binary,
		).CombinedOutput(); combinedOutputError != nil {
			parallelTSanProbe.reason = fmt.Sprintf("clang -fsanitize=thread: %v: %s", combinedOutputError, output)
			return
		}
		if output, combinedOutputError := exec.CommandContext(
			timeoutContext,
			binary,
		).CombinedOutput(); combinedOutputError != nil {
			parallelTSanProbe.reason = fmt.Sprintf("TSan probe runtime: %v: %s", combinedOutputError, output)
			return
		}
		parallelTSanProbe.available = true
	})
	if !parallelTSanProbe.available {
		test.Logf("Darwin TSan unavailable: %s", parallelTSanProbe.reason)
	}
	return parallelTSanProbe.available
}

func TestParallelMutant_view_parent_units(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "view_parent_units")
}

func TestParallelMutant_view_owner_count(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "view_owner_count")
}

func TestParallelMutant_ascii_character_write(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "ascii_character_write")
}

func TestParallelMutant_skip_items_share(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "skip_items_share")
}

func TestParallelMutant_shared_cursor_id(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "shared_cursor_id")
}

func TestParallelMutant_shared_cursor_write(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "shared_cursor_write")
}

func TestParallelMutant_lazy_cache(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "lazy_cache")
}

func TestParallelMutant_plain_shared_count(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "plain_shared_count")
}

func TestParallelMutant_field_cache(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "field_cache")
}

func TestParallelMutant_remote_free(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "remote_free")
}

func TestParallelMutant_result_order(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "result_order")
}

func TestParallelMutant_reused_graph(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "reused_graph")
}

func TestParallelMutant_oversized_slot(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "oversized_slot")
}

func TestParallelMutant_fixed_grain(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "fixed_grain")
}

func TestParallelMutant_eager_strings(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "eager_strings")
}

func TestParallelMutant_for_in_keys_shared(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "for_in_keys_shared")
}

func TestParallelMutant_one_worker(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "one_worker")
}

func TestParallelMap_numbers_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "numbers", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_numbers_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "numbers", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_numbers_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "numbers", native_runtime.Options{Count: true})
}

func TestParallelMap_numbers_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "numbers", native_runtime.Options{})
}

func TestParallelMap_numbers_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "numbers", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_strings_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "strings", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_strings_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "strings", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_strings_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "strings", native_runtime.Options{Count: true})
}

func TestParallelMap_strings_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "strings", native_runtime.Options{})
}

func TestParallelMap_strings_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "strings", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_objects_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "objects", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_objects_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "objects", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_objects_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "objects", native_runtime.Options{Count: true})
}

func TestParallelMap_objects_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "objects", native_runtime.Options{})
}

func TestParallelMap_objects_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "objects", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_map_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "map", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_map_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "map", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_map_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "map", native_runtime.Options{Count: true})
}

func TestParallelMap_map_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "map", native_runtime.Options{})
}

func TestParallelMap_map_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "map", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_fresh_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "fresh", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_fresh_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "fresh", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_fresh_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "fresh", native_runtime.Options{Count: true})
}

func TestParallelMap_fresh_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "fresh", native_runtime.Options{})
}

func TestParallelMap_fresh_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "fresh", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_nested_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_nested_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_nested_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested", native_runtime.Options{Count: true})
}

func TestParallelMap_nested_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested", native_runtime.Options{})
}

func TestParallelMap_nested_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "nested", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_exception_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "exception", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_exception_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "exception", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_exception_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "exception", native_runtime.Options{Count: true})
}

func TestParallelMap_exception_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "exception", native_runtime.Options{})
}

func TestParallelMap_exception_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "exception", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_nested_exception_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested_exception", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_nested_exception_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested_exception", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_nested_exception_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested_exception", native_runtime.Options{Count: true})
}

func TestParallelMap_nested_exception_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "nested_exception", native_runtime.Options{})
}

func TestParallelMap_nested_exception_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "nested_exception", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMap_million_asan(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "million", native_runtime.Options{Sanitize: true})
}

func TestParallelMap_million_asan_slabs(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "million", native_runtime.Options{Sanitize: true, Slabs: true})
}

func TestParallelMap_million_count(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "million", native_runtime.Options{Count: true})
}

func TestParallelMap_million_release(test *testing.T) {
	test.Parallel()
	parallelMapMode(test, "million", native_runtime.Options{})
}

func TestParallelMap_million_tsan(test *testing.T) {
	test.Parallel()
	if !parallelTSan(test) {
		test.Skip("TSan is unavailable on this platform; see capability probe")
	}
	parallelMapMode(test, "million", native_runtime.Options{ThreadSanitize: true})
}

func TestParallelMutant_fixture_shared_counter(test *testing.T) {
	test.Parallel()
	parallelCheckMutant(test, "fixture_shared_counter")
}
