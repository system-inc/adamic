package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// Refused record shapes are pinned by TestRecordRefusal* in records_refusal_test.go.
func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/records_refuse/r24.a", false, false})
	for _, name := range []string{
		"operations",
		"ownership",
		"for_in",
		"census",
		"scalars",
		"optional",
		"narrowed_reference",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/records_" + name + ".a", true, false})
	}
}

// The native oracle also consumes these fixtures. This separate check allows the
// JavaScript lowering to be held to Node while checked native declarations arrive.
func TestRecordJavaScriptAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"operations", "ownership", "for_in", "census", "scalars", "optional"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/records_"+name+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want, got := onNode(test, path), onJavaScriptBackend(test, program)
			if diff := disagreement(want, got); diff != "" {
				test.Fatalf("%s: Node %+v; lowered %+v", diff, want, got)
			}
		})
	}
}

func TestRecordOperationMutants(test *testing.T) {
	test.Parallel()
	for _, mutant := range []struct{ name, fixture, find, replace, helper string }{
		{
			"read",
			"operations",
			"adamic_record_get(",
			"record_mutant_get(",
			`static adamic_value *record_mutant_get(const adamic_record *r,const adamic_string *k) { static adamic_value copy; adamic_value *slot=adamic_record_get_own(r,k); if(slot==NULL)return NULL; copy=*slot;copy.number+=1;return &copy;}`,
		},
		{
			"write",
			"operations",
			"adamic_record_set(",
			"record_mutant_set(",
			`static void record_mutant_set(adamic_record *r,adamic_string *k,adamic_value v) {v.number+=1;adamic_record_set(r,k,v);}`,
		},
		{
			"delete",
			"operations",
			"adamic_record_delete(",
			"record_mutant_delete(",
			`static bool record_mutant_delete(adamic_record *r,const adamic_string *k) {(void)r;(void)k;return true;}`,
		},
		{
			"in",
			"operations",
			"adamic_record_has(",
			"record_mutant_has(",
			`static bool record_mutant_has(const adamic_record *r,const adamic_string *k) {return !adamic_record_has(r,k);}`,
		},
		{
			"has_own",
			"operations",
			"adamic_record_has_own(",
			"record_mutant_has_own(",
			`static bool record_mutant_has_own(const adamic_record *r,const adamic_string *k) {return !adamic_record_has_own(r,k);}`,
		},
		{
			"keys",
			"operations",
			"adamic_record_keys(",
			"record_mutant_keys(",
			`static adamic_array *record_mutant_keys(const adamic_record *r) {adamic_array *a=adamic_record_keys(r);if(a->length>1){adamic_value first=a->elements[0];a->elements[0]=a->elements[1];a->elements[1]=first;}return a;}`,
		},
		{
			"values",
			"operations",
			"adamic_record_iterator_next(",
			"record_mutant_next(",
			`static bool record_mutant_next(adamic_record_iterator *it,adamic_string **k,adamic_value *v) {bool more=adamic_record_iterator_next(it,k,v);if(more)v->number+=1;return more;}`,
		},
		{
			"entries",
			"operations",
			"adamic_record_iterator_next(",
			"record_mutant_next(",
			`static bool record_mutant_next(adamic_record_iterator *it,adamic_string **k,adamic_value *v) {bool more=adamic_record_iterator_next(it,k,v);if(more)*k=&adamic_string_empty;return more;}`,
		},
		{
			"spread",
			"operations",
			"adamic_record_define(",
			"record_mutant_define(",
			`static void record_mutant_define(adamic_record *r,adamic_string *k,adamic_value v) {v.number+=1;adamic_record_define(r,k,v);}`,
		},
		{
			"for_in",
			"for_in",
			"adamic_record_for_in_keys(",
			"record_mutant_keys(",
			`static adamic_array *record_mutant_keys(const adamic_record *r) {(void)r;return adamic_array_make(0,adamic_ir_Union);}`,
		},
		{"stringify", "operations", "adamic_json_record", "adamic_json_map", ""},
	} {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/records_"+mutant.fixture+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			code := native.C(program)
			changed := strings.ReplaceAll(code, mutant.find, mutant.replace)
			if code == changed {
				test.Fatal("mutant changed no code")
			}
			if mutant.helper != "" {
				changed = insertCollectionMutant(changed, mutant.helper)
			}
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(changed, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			got := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=0", "UBSAN_OPTIONS=halt_on_error=1"}, binary)
			if got.exitCode != 0 || len(got.stderr) > 0 {
				test.Fatalf("mutant must run cleanly: %+v", got)
			}
			if diff := disagreement(onNode(test, path), got); diff != "stdout differs" {
				test.Fatalf("mutant survived: %q", diff)
			}
			test.Log("caught by Node stdout comparison, clean exit and sanitizers")
		})
	}
}

func TestRecordPrototypeMutant(test *testing.T) {
	test.Parallel()
	if !recordRefusalMutant(test, "prototype_read") {
		return
	}
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/records_refused/records_prototype_read.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	// This is JavaScript's actual inherited function, rather than an invented sentinel.
	start := strings.Index(code, "const adamicRecordGet =")
	end := strings.Index(code[start:], "const adamicRecordHas =") + start
	mutated := code[:start] + "const adamicRecordGet = (record,key) => record[key];\n" + code[end:]
	file := filepath.Join(test.TempDir(), "mutant.mjs")
	if writeError := os.WriteFile(file, []byte(mutated), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got, want := onNode(test, file), onJavaScriptBackend(test, program)
	if got.exitCode != 0 || want.exitCode != 70 || disagreement(want, got) == "" {
		test.Fatalf("prototype mutant survived: mutant %+v; checked %+v", got, want)
	}
	test.Log("prototype read-through caught by checked exit 70; mutant runs as Node")
}

func TestRecordOwnershipMutant(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("this mutant uses LeakSanitizer")
	}
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/records_ownership.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := native.C(program)
	// Keeping the iterator forever preserves all output, but leaks its record and keys.
	changed := strings.ReplaceAll(code, "adamic_release(", "(void)(")
	if changed == code {
		test.Fatal("mutant changed no releases")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(changed, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	got := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, binary)
	if diff := disagreement(onNode(test, path), got); diff != "" {
		test.Fatalf("mutant should preserve output: %s", diff)
	}
	report := leak_check.Report(test, changed, binary)
	if !strings.Contains(report, "LeakSanitizer") {
		test.Fatalf("ownership mutant survived: %s", report)
	}
	test.Log("lost releases caught by LeakSanitizer alone")
}

func TestRecordCoalesceMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/records_census.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	changed := strings.ReplaceAll(
		code,
		"adamicRecordGet(r,k) ?? adamicRecordSet(r,k,make())",
		"adamicRecordSet(r,k,make())",
	)
	if code == changed {
		test.Fatal("mutant changed no coalescing write")
	}
	file := filepath.Join(test.TempDir(), "mutant.mjs")
	if writeError := os.WriteFile(file, []byte(changed), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got := onNode(test, file)
	if got.exitCode != 0 || disagreement(onNode(test, path), got) != "stdout differs" {
		test.Fatalf("eager fallback mutant survived: %+v", got)
	}
	test.Log("eager/repeated ??= fallback caught by Node stdout comparison")
}

func TestRecordNarrowingMutant(test *testing.T) {
	test.Parallel()
	if !recordRefusalMutant(test, "narrowed_number") {
		return
	}
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/records_refused/records_narrowed_number.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	changed := strings.ReplaceAll(code, "value === undefined ? panic(message) : value", "value")
	if code == changed {
		test.Fatal("mutant changed no narrowed read check")
	}
	file := filepath.Join(test.TempDir(), "mutant.mjs")
	if writeError := os.WriteFile(file, []byte(changed), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	got, want := onNode(test, file), onJavaScriptBackend(test, program)
	if got.exitCode != 0 || want.exitCode != 70 || disagreement(want, got) == "" {
		test.Fatalf("stale narrowing mutant survived: mutant %+v; checked %+v", got, want)
	}
	test.Log("unchecked deleted scalar read caught by checked exit 70")
}

// This witness must stop at its registered construct, with the same reason.
func TestRecordR24StringConversionRefusalPin(test *testing.T) {
	test.Parallel()
	path := "go/tests/oracle/testdata/records_refuse/r24.a"
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, absolute)
	const reason = "String conversion of an object, array, map or function (ToPrimitive is not lowered)"
	const location = "r24.a:6:"
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		!strings.Contains(loweredError.Error(), reason) ||
		!strings.Contains(notYet.Where, location) {
		test.Fatalf("want located refusal %q at %s: %v", reason, location, loweredError)
	}
	test.Logf("%v", loweredError)
}
