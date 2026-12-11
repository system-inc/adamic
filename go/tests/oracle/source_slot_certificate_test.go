package oracle

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// Rule C's source-slot certificate (#2msw6t8): a plain write of an object field through a checked view
// is admitted, and every read of the field's name whose type doesn't hold what the slot can (every view
// write and every declaration's type, undefined where one is optional) is checked, so a lie stops loudly
// at the read. Each program here is one road a slot is read by. Its outcome is one of three, and never a
// misread: notyet, lowering's stop; agrees, natively, sanitized and on JavaScript as Node runs it; or
// stops, each backend exiting 70 at a checked read where Node runs on, having printed only what Node
// printed before it. Checked and unchecked are the lines whose reads of field must be checked or must not.
// Mutants (Loom job J-7kv72wc): sourceSlotHeld answering true, or the check dropped for every read with a
// source position, and hazard.ts and the two destructuring stops misread natively (2.535e-321 printed
// for raw.child.other); the declared part of W dropped, and declared_narrower.ts's read goes unchecked.
// structuredClone has no pin: the library Adamic checks against doesn't declare it. The six stops,
// hazard.ts's, the two destructuring roads', road_array_element.ts's, road_closure_later.ts's and
// road_record_made.ts's, are ruled negative witnesses (#2msw6t8, Adamic.md#casts.a-file-checked-downcast) listed in
// go/tests/admission/negative-witnesses.json, and each one's _repaired.ts twin writes through the
// object itself with no downcast, so its reads stay unchecked and it agrees. Mutant (Loom job J-9pd5fcz):
// the toString and valueOf name check dropped, and both road_to_primitive rows lower and stop at raw's read.
// Ruling: Adamic.md#shapes.view-field-write.
func TestSourceSlotCertificate(test *testing.T) {
	test.Parallel()
	const nullableWrite = "stage 0 can't lower writing a checked object field that may hold undefined or null"
	const uncheckedCast = "Adamic 0.1 refuses a cast the runtime can't check"
	const certificateStop = "stage 0 can't lower writing a checked object field without its source-slot type certificate"
	const scalarNullishWrite = "stage 0 can't lower writing undefined or null into a checked field"
	directory := "go/tests/oracle/testdata/source_slot_certificate/"
	for _, pin := range []struct {
		file, outcome, field string
		checked, unchecked   []int
	}{
		{
			file:    "hazard.ts",
			outcome: "stops: adamic: panic: field read failed: raw.child.other is not initialized",
			field:   "child",
			checked: []int{17},
		},
		{file: "hazard_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{16, 17}},
		{file: "declared_narrower.ts", outcome: "agrees", field: "child", checked: []int{15}},
		{file: "flow_node.ts", outcome: "notyet: 17:1: " + nullableWrite, field: "flowNode"},
		{file: "flow_node_optional.ts", outcome: "notyet: 15:1: " + nullableWrite, field: "flowNode"},
		{file: "required_fresh.ts", outcome: "notyet: 24:13: " + uncheckedCast, field: "flowNode"},
		{file: "required_fresh_generic.ts", outcome: "notyet: 23:12: " + uncheckedCast, field: "flowNode"},
		{
			file:    "road_computed_key.ts",
			outcome: "notyet: 14:20: Adamic 0.1 refuses view member read by element access",
			field:   "child",
		},
		{
			file:    "road_key_variable.ts",
			outcome: "notyet: 15:20: Adamic 0.1 refuses view member read by element access",
			field:   "child",
		},
		{
			file:    "road_destructure_declaration.ts",
			outcome: "stops: adamic: panic: field read failed: child.other is not initialized",
			field:   "child",
			checked: []int{17},
		},
		{file: "road_destructure_declaration_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{16, 17}},
		{
			file:    "road_destructure_parameter.ts",
			outcome: "stops: adamic: panic: field read failed: child.other is not initialized",
			field:   "child",
			checked: []int{17},
		},
		{file: "road_destructure_parameter_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{16, 17}},
		{
			file:    "road_destructure_for_of.ts",
			outcome: "stops: adamic: panic: field read failed: child.other is not initialized",
			field:   "child",
			checked: []int{17},
		},
		{file: "road_destructure_for_of_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{16, 17}},
		{file: "road_destructure_catch.ts", outcome: "notyet: 18:23: " + uncheckedCast, field: "child"},
		{
			file:    "road_destructure_catch_any.ts",
			outcome: "notyet: 15:11: stage 0 can't lower throwing an object that isn't an Error",
			field:   "child",
		},
		{
			file:    "road_destructure_nested.ts",
			outcome: "notyet: 15:5: stage 0 can't lower a nested destructuring pattern",
			field:   "child",
		},
		// child.other reads the slot's value through the binding's type, which no view checks, and was NotYet as
		// #80cs7rz's widened read until #zpzm9ta checked it where it's made. Its stop is a ruled negative witness under
		// Adamic.md#casts.view-checked-everywhere, and its repaired twin writes through raw, with no downcast, and
		// agrees.
		{
			file:    "road_destructure_assignment.ts",
			outcome: "stops: adamic: panic: field read failed: child.other is not initialized",
			field:   "child",
		},
		{file: "road_destructure_assignment_repaired.ts", outcome: "agrees", field: "child"},
		{
			file:    "road_array_element.ts",
			outcome: "stops: adamic: panic: field read failed: first.child.other is not initialized",
			field:   "child",
			checked: []int{18},
		},
		{file: "road_array_element_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{18}},
		{
			file:    "road_closure_later.ts",
			outcome: "stops: adamic: panic: field read failed: raw.child.other is not initialized",
			field:   "child",
			checked: []int{16},
		},
		{file: "road_closure_later_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{16}},
		{
			file:    "road_record_made.ts",
			outcome: "stops: adamic: panic: field read failed: made.child.other is not initialized",
			field:   "child",
			checked: []int{13},
		},
		{file: "road_record_made_repaired.ts", outcome: "agrees", field: "child", unchecked: []int{13}},
		{file: "road_spread.ts", outcome: "notyet: 14:16: stage 0 can't lower a whole-object copy", field: "child"},
		{
			file:    "road_object_assign.ts",
			outcome: "notyet: 14:32: stage 0 can't lower Object.assign adding a field to its target's fixed shape",
			field:   "child",
		},
		{file: "road_object_values.ts", outcome: "notyet: 14:20: Adamic 0.1 refuses Object.values", field: "child"},
		{file: "road_object_entries.ts", outcome: "notyet: 14:27: Adamic 0.1 refuses Object.entries", field: "child"},
		{file: "road_for_in.ts", outcome: "agrees", field: "child"},
		{file: "road_json_stringify.ts", outcome: "notyet: 12:1: " + certificateStop, field: "child"},
		{
			file:    "road_reflect_get.ts",
			outcome: "notyet: 14:23: stage 0 can't lower Reflect.get other than",
			field:   "child",
		},
		{
			file:    "road_reflect_get_object.ts",
			outcome: "notyet: 14:42: stage 0 can't lower Reflect.get of a value not held as unknown",
			field:   "child",
		},
		{
			file:    "road_reflect_get_unknown.ts",
			outcome: "notyet: 15:42: stage 0 can't lower Reflect.get of a value that may be null or undefined",
			field:   "child",
		},
		{file: "road_method_call.ts", outcome: "notyet: 12:1: " + certificateStop, field: "child"},
		{file: "road_bound_method.ts", outcome: "notyet: 12:1: " + certificateStop, field: "child"},
		{file: "road_to_primitive_to_string.ts", outcome: "notyet: 12:1: " + certificateStop, field: "toString"},
		{file: "road_to_primitive_value_of.ts", outcome: "notyet: 12:1: " + certificateStop, field: "valueOf"},
		{
			file:    "road_getter_dispatcher.ts",
			outcome: "notyet: 22:24: stage 0 can't lower a checked view read whose receiver may own an accessor of the same name",
			field:   "child",
		},
		// Rule C's scalar arm (#f95gkw2): a write that can store undefined or null into a checked field held other than
		// as an object, which the plain checked write can't take, is NotYet; a string the slot holds writes as before.
		{file: "scalar_undefined.ts", outcome: "notyet: 15:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_string.ts", outcome: "agrees", field: "note"},
		{file: "scalar_stored_undefined.ts", outcome: "notyet: 15:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_optional.ts", outcome: "notyet: 15:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_number.ts", outcome: "notyet: 12:1: " + scalarNullishWrite, field: "count"},
		{file: "scalar_maybe_value.ts", outcome: "notyet: 17:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_null.ts", outcome: "notyet: 12:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_keyed.ts", outcome: "notyet: 13:1: " + scalarNullishWrite, field: "note"},
		{file: "scalar_logical_assign.ts", outcome: "notyet: 15:1: " + scalarNullishWrite, field: "note"},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, directory+pin.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 {
				test.Fatalf("Node: %+v", truth)
			}
			program, loweredError := lowered(test, path)
			var outcome string
			var reads []string
			if loweredError != nil {
				outcome = "notyet: " + strings.ReplaceAll(loweredError.Error(), path+":", "")
				var notYet *lower.NotYet
				var refused *lower.Refused
				if !errors.As(loweredError, &notYet) && !errors.As(loweredError, &refused) {
					test.Errorf("want a stop, got %v", loweredError)
				}
			} else {
				reads = sourceSlotReads(program, pin.field)
				outcome = sourceSlotOutcome(test, program, truth)
			}
			test.Logf("PIN %s: %s reads=%v", pin.file, outcome, reads)
			if strings.HasPrefix(outcome, "misread") {
				test.Errorf("%s misreads the slot: %s", pin.file, outcome)
			}
			if pin.outcome != "" && !strings.HasPrefix(outcome, pin.outcome) {
				test.Errorf("outcome: want %q, got %q", pin.outcome, outcome)
			}
			for _, want := range []struct {
				lines   []int
				checked bool
			}{{pin.checked, true}, {pin.unchecked, false}} {
				for _, line := range want.lines {
					if !slices.Contains(reads, strconv.Itoa(line)+":"+strconv.FormatBool(want.checked)) {
						test.Errorf(
							"line %d: want a read of %s checked=%t, got %v",
							line,
							pin.field,
							want.checked,
							reads,
						)
					}
				}
			}
		})
	}
}

// sourceSlotOutcome runs a lowered program natively, sanitized and on JavaScript and names what all
// three did against Node's truth: agrees, stops with the first line of the stop, or misread with the
// backend that did. Backends that differ in kind are listed each.
func sourceSlotOutcome(test *testing.T, program *ir.Program, truth run) string {
	test.Helper()
	sanitized, _ := nativelyUncached(test, program)
	runs := map[string]run{
		"native":     releasedUncached(test, program),
		"sanitized":  sanitized,
		"javascript": onJavaScriptBackend(test, program),
	}
	outcomes := map[string]string{}
	for backend, got := range runs {
		switch {
		case disagreement(truth, got) == "":
			outcomes[backend] = "agrees"
		case got.exitCode == 70 &&
			bytes.HasPrefix(truth.stdout, got.stdout) &&
			bytes.Contains(got.stderr, []byte("panic: ")):
			outcomes[backend] = "stops: " + strings.SplitN(string(got.stderr), "\n", 2)[0]
		default:
			outcomes[backend] = "misread on " +
				backend +
				": exit " +
				strconv.Itoa(got.exitCode) +
				" stdout " +
				strconv.Quote(string(got.stdout)) +
				" stderr " +
				strconv.Quote(string(got.stderr))
		}
	}
	if outcomes["native"] == outcomes["sanitized"] && outcomes["native"] == outcomes["javascript"] {
		return outcomes["native"]
	}
	var each []string
	for _, backend := range []string{"native", "sanitized", "javascript"} {
		if strings.HasPrefix(outcomes[backend], "misread") {
			return outcomes[backend]
		}
		each = append(each, backend+" "+outcomes[backend])
	}
	return strings.Join(each, "; ")
}

// sourceSlotReads is every read of field in a lowered program, each as its source line and whether the
// program checks it (Program.CheckedRead), sorted: "9:true". A read with no source position is "0".
func sourceSlotReads(program *ir.Program, field string) []string {
	var reads []string
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				visit(value.Elem())
			}
		case reflect.Struct:
			if read, ok := value.Interface().(ir.Property); ok && read.Name == field {
				line := "0"
				if parts := strings.Split(read.ViewWhere, ":"); len(parts) >= 3 {
					line = parts[len(parts)-2]
				}
				reads = append(reads, line+":"+strconv.FormatBool(program.CheckedRead(read)))
			}
			for index := 0; index < value.NumField(); index++ {
				if value.Type().Field(index).IsExported() {
					visit(value.Field(index))
				}
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				visit(value.Index(index))
			}
		}
	}
	visit(reflect.ValueOf(program.Main))
	for _, function := range program.Functions {
		visit(reflect.ValueOf(function.Body))
	}
	sort.Strings(reads)
	return reads
}
