package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

// Probe for #k6ge43j, never for main: does a bind whose target's type is no call's callee, no
// callback argument and no local's type lower with no FunctionTypeTargets row for its bound invoke,
// and disagree with Node? Each p binds a value held somewhere other than a local; each c binds the
// same value first kept in a local. Each b is a benign twin that should lower, so its row can be read.
func TestBoundRowProbe(t *testing.T) {
	const callOne = "function callOne(f: (y: number) => number): number { return f(2); }\n"
	const callTwo = "function callTwo(f: (x: number, y: number) => number): number { return f(1, 2); }\n"
	const holder = "const holder: { f: (x: number) => number } = { f: (x: number, y?: number) => y === undefined ? x : x + y };\n"
	const counter = "const holder: { f: (x: number) => number } = { f: function (x: number, y?: number): number { return arguments.length * 100 + x * 10 + (y ?? 0); } };\n"
	const tuple = "const fs: [(x: number) => number] = [function (x: number, y?: number): number { return arguments.length * 100 + x * 10 + (y ?? 0); }];\n"
	const make = "function make(): (x: number) => number { return (x: number, y?: number) => y === undefined ? x : x + y; }\n"
	const benignHolder = "const holder: { f: (x: number) => number } = { f: (x: number) => x * 10 };\n"
	const benignMake = "function make(): (x: number) => number { return (x: number) => x * 10; }\n"
	const generic = "function bindIt<T>(f: (x: T) => T): (x: T) => T { return f.bind(undefined); }\nconst two = (x: number, y?: number): number => y === undefined ? x : x + y;\n"
	for _, probe := range []struct{ name, source string }{
		{"p1", callOne + holder + "const g = holder.f.bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"c1", callOne + holder + "const t = holder.f;\nconst g = t.bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"p1as", callOne + holder + "const g = (holder.f as (x: number) => number).bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"p2", callOne + counter + "const g = holder.f.bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"c2", callOne + counter + "const t = holder.f;\nconst g = t.bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"p3", callTwo + tuple + "console.log(String(callTwo(fs[0].bind(undefined))));\n"},
		{"c3", callTwo + tuple + "const t = fs[0];\nconsole.log(String(callTwo(t.bind(undefined))));\n"},
		{"p3as", callTwo + tuple + "console.log(String(callTwo((fs[0] as (x: number) => number).bind(undefined))));\n"},
		{"p4", callTwo + make + "console.log(String(callTwo(make().bind(undefined))));\n"},
		{"c4", callTwo + make + "const t = make();\nconsole.log(String(callTwo(t.bind(undefined))));\n"},
		{"p6", callTwo + generic + "console.log(String(callTwo(bindIt<number>(two))));\n"},
		{"b1", callOne + benignHolder + "const g = holder.f.bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"b1as", callOne + benignHolder + "const g = (holder.f as (x: number) => number).bind(undefined, 1);\nconsole.log(String(callOne(g)));\n"},
		{"b4", callTwo + benignMake + "console.log(String(callTwo(make().bind(undefined))));\n"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "main.ts")
			if err := os.WriteFile(path, []byte(probe.source), 0o644); err != nil {
				t.Fatal(err)
			}
			node := onNode(t, path)
			program, err := lowered(t, path)
			if err != nil {
				fmt.Printf("ROW %s: refused %q key=n/a row=n/a node=%q native=n/a js=n/a\n", probe.name, strings.ReplaceAll(err.Error(), filepath.Dir(path)+"/", ""), node.stdout)
				return
			}
			keys := []string{}
			rows := []string{}
			for index := range program.Functions {
				if program.Functions[index].Source.Role != "bound_function" {
					continue
				}
				boundInvokes(reflect.ValueOf(program.Functions[index].Body), func(call ir.CallClosure) {
					targets, present := program.FunctionTypeTargets[call.FunctionType]
					if !present {
						keys = append(keys, "missing")
						bounded := program.ClosureTargets(call)
						rows = append(rows, fmt.Sprintf("%s/args%d:closureTargets%s,unknown=%t", program.Functions[index].Name, len(call.Arguments), describeTargets(program, bounded.Functions), bounded.Unknown))
						return
					}
					keys = append(keys, "present")
					rows = append(rows, fmt.Sprintf("%s/args%d:%s", program.Functions[index].Name, len(call.Arguments), describeTargets(program, targets)))
				})
			}
			native, _ := natively(t, program)
			javaScript := onJavaScriptBackend(t, program)
			fmt.Printf("ROW %s: lowered key=%s row=%s node=%q native=%q(exit %d) js=%q(exit %d)\n", probe.name, strings.Join(keys, ","), strings.Join(rows, ";"), node.stdout, native.stdout, native.exitCode, javaScript.stdout, javaScript.exitCode)
		})
	}
}

// describeTargets names each target function with its declared parameter count and whether it reads
// arguments.
func describeTargets(program *ir.Program, targets []int) string {
	names := []string{}
	for _, target := range targets {
		function := program.Functions[target]
		name := fmt.Sprintf("%s(%d)", function.Name, len(function.Parameters))
		if function.ReadsArguments {
			name += "+arguments"
		}
		names = append(names, name)
	}
	return "[" + strings.Join(names, " ") + "]"
}

// boundInvokes calls found with every bound CallClosure reachable from value.
func boundInvokes(value reflect.Value, found func(ir.CallClosure)) {
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			boundInvokes(value.Elem(), found)
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			boundInvokes(value.Index(index), found)
		}
	case reflect.Struct:
		if value.CanInterface() {
			if call, ok := value.Interface().(ir.CallClosure); ok && call.Bound {
				found(call)
			}
		}
		for index := 0; index < value.NumField(); index++ {
			if value.Type().Field(index).IsExported() {
				boundInvokes(value.Field(index), found)
			}
		}
	}
}
