package worker

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestWorkerEnvironmentShapeStops(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ name, kind, form string }{
		{"e01", "notyet", "Object.keys"},
		{"e02", "notyet", "Object.keys"},
		{"e10", "notyet", "Marker"},
		{"in", "notyet", "in"},
		{"keys", "notyet", "Object.keys"},
		{"values", "notyet", "Object.values"},
		{"entries", "notyet", "Object.entries"},
		{"for_in", "notyet", "for...in"},
		{"spread", "notyet", "spread"},
		{"json", "notyet", "JSON.stringify"},
		{"has_own", "notyet", "hasOwnProperty"},
		{"reflect", "notyet", "Reflect.ownKeys"},
		{"object", "notyet", "object"},
		{"array_unknown", "notyet", "unknown"},
		{"unknown", "notyet", "unknown"},
		{"record", "notyet", "unknown"},
		{"structural", "notyet", "ZONE"},
		{"union", "notyet", "Environment | undefined"},
		{"alias_keys", "notyet", "Object.keys"},
		{"let", "refused", "slot"},
		{"array", "refused", "slot"},
		{"class_field", "refused", "slot"},
		{"parameter_write", "refused", "destructured parameter field"},
		{"optional_parameter", "refused", "slot"},
		{"module_binding", "refused", "slot"},
		{"array_temp", "refused", "array element slot"},
		{"object_temp", "refused", "object field slot"},
		{"generic_new", "notyet", "generic argument"},
		{"generic_rest", "notyet", "generic argument"},
		{"return", "refused", "slot"},
		{"promise_return", "refused", "slot"},
		{"rest_destructure", "notyet", "spread"},
		{"generic_argument", "notyet", "generic argument"},
		{"this_parameter", "refused", "slot"},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{filepath.Join("testdata/environment_shape", pin.name+".a")})
			if loadError != nil {
				test.Fatal(loadError)
			}
			types, release := program.Checker(context.Background(), program.Files()[0])
			_, environment, checkedWorkerEnvironmentError := checkedWorkerEnvironment(types, program)
			if checkedWorkerEnvironmentError != nil {
				release()
				test.Fatal(checkedWorkerEnvironmentError)
			}
			checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(program, types, environment, nil)
			release()
			var notyet *lower.NotYet
			var refused *lower.Refused
			valid := (pin.kind == "notyet" && errors.As(checkWorkerEnvironmentError, &notyet)) ||
				(pin.kind == "refused" && errors.As(checkWorkerEnvironmentError, &refused))
			if !valid || !strings.Contains(checkWorkerEnvironmentError.Error(), pin.form) {
				// The class-field mutant must also pass ordinary lowering, not merely
				// another preflight. Print that outcome at this pin's catch line.
				if pin.name == "class_field" && checkWorkerEnvironmentError == nil {
					_, ordinary := lower.Lower(context.Background(), program)
					test.Logf("class-field road ordinary lowering: %v", ordinary)
				}
				test.Fatalf(
					"environment boundary %s want %s naming %q, got %v",
					pin.name,
					pin.kind,
					pin.form,
					checkWorkerEnvironmentError,
				)
			}
			if notyet != nil && !strings.Contains(notyet.What, "waits on a bridge that passes Workers' own env") {
				test.Fatalf("environment lifting condition missing: %v", checkWorkerEnvironmentError)
			}
			test.Log(checkWorkerEnvironmentError)
		})
	}
}

func TestWorkerEnvironmentFieldReadRoads(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"const_destructure",
		"parameter_destructure",
		"optional_read",
		"exact_alias",
		"exact_argument",
		"unrelated_interface",
		"async_field_read",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			out := filepath.Join(test.TempDir(), "worker")
			if buildError := Build(filepath.Join("testdata/environment_shape", name+".a"), out); buildError != nil {
				test.Fatalf("environment field read build: %v", buildError)
			}
			script := `import assert from 'node:assert/strict';const {default:w}=await import(process.argv[1]);const r=await w.fetch(new Request('https://test/ok'),{ZONE:'z',GREETING:'hi',EXTRA:'secret'});assert.equal(r.status,200);assert.equal(await r.text(),process.argv[2]);`
			want := "/ok"
			if name == "parameter_destructure" || name == "async_field_read" {
				want = "zhi/ok"
			}
			command := exec.CommandContext(
				test.Context(),
				"node",
				"--input-type=module",
				"-e",
				script,
				filepath.Join(out, "worker.mjs"),
				want,
			)
			if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("environment field read execution: %v\n%s", combinedOutputError, report)
			}
		})
	}
}

func TestWorkerEnvironmentShapeRefusalWritesNothing(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"keys", "class_field", "parameter_write"} {
		out := filepath.Join(test.TempDir(), "worker")
		if buildError := Build(filepath.Join("testdata/environment_shape", name+".a"), out); buildError == nil {
			test.Fatalf("environment %s build admitted", name)
		}
		// Build's no-output contract is shared with the signature and bridge checks.
		if _, statError := os.Stat(out); !os.IsNotExist(statError) {
			test.Fatalf("environment refusal wrote output: %v", statError)
		}
	}
}

func TestWorkerEnvironmentMissingTypeIsCompilerBug(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{filepath.Join("testdata/environment_shape", "class_field.a")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	types, release := program.Checker(context.Background(), program.Files()[0])
	defer release()
	checkWorkerEnvironmentError := lower.CheckWorkerEnvironment(program, types, nil, nil)
	const want = "worker: compiler bug: two-parameter handle has no checked environment type"
	if checkWorkerEnvironmentError == nil || checkWorkerEnvironmentError.Error() != want {
		test.Fatalf("missing checked environment: got %v, want %s", checkWorkerEnvironmentError, want)
	}
}

func TestWorkerEnvironmentEmptyShapeStops(test *testing.T) {
	test.Parallel()
	out := filepath.Join(test.TempDir(), "worker")
	buildError := Build(filepath.Join("testdata/environment_shape", "empty_keys.a"), out)
	var stop *lower.NotYet
	if !errors.As(buildError, &stop) ||
		!strings.HasPrefix(stop.What, "worker environment ") ||
		!strings.Contains(stop.What, "Object.keys") ||
		!strings.Contains(stop.What, "waits on a bridge that passes Workers' own env") {
		test.Fatalf(
			"empty environment observation: want boundary NotYet naming Object.keys and its lifting condition, got %v",
			buildError,
		)
	}
	if _, statError := os.Stat(out); !os.IsNotExist(statError) {
		test.Fatalf("empty environment observation wrote output: %v", statError)
	}
	test.Log(stop)
}

// The environment check admits a destructuring pattern as field reads without
// putting its names through declared(), as env.x and env["x"] do. These roads stop
// today only through neighbor rules, pinned here by those rules' own words (Adamic,
// #bxaz0p1). If one of them lifts, its name must go through declared() first: a
// computed or undeclared name is the environment observation NotYet.
func TestWorkerEnvironmentDestructuringNeighborStops(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ name, words string }{
		{"inherited_destructure", "refuses inherited library member toString read as an own field"},
		{"inherited_parameter_destructure", "refuses inherited library member constructor read as an own field"},
		{"inherited_handle_destructure", "refuses inherited library member toString read as an own field"},
		{"computed_variable_destructure", "TS2537"},
		{"computed_literal_destructure", "can't lower a computed field name yet"},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			out := filepath.Join(test.TempDir(), "worker")
			buildError := Build(filepath.Join("testdata/environment_shape", pin.name+".a"), out)
			if buildError == nil || !strings.Contains(buildError.Error(), pin.words) {
				test.Fatalf(
					"environment destructuring %s: want the stop naming %q, got %v",
					pin.name,
					pin.words,
					buildError,
				)
			}
			if _, statError := os.Stat(out); !os.IsNotExist(statError) {
				test.Fatalf("environment destructuring %s wrote output: %v", pin.name, statError)
			}
			test.Log(buildError)
		})
	}
}
