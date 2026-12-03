package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestNodeProcessPerformanceAliasABI(test *testing.T) {
	test.Parallel()
	for name, source := range map[string]string{
		"direct options": "performance.measure('x',{start:0});",
		"alias options":  "const p=performance; p.measure('x',{start:0,end:0});",
		"mark options":   "const p=performance; p.mark('x',{startTime:0});",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, "import {performance} from 'node:perf_hooks'; "+source)
			var missing *NotYet
			if !errors.As(lowerSourceError, &missing) || !strings.Contains(missing.What, "performance.") {
				test.Fatalf("want performance ABI refusal, got %v", lowerSourceError)
			}
		})
	}
	for name, source := range map[string]string{
		"alias strings":  "const p=performance; p.mark('x'); p.measure('x'); p.clearMarks(); p.clearMeasures(undefined); console.log(String(p.now()));",
		"void interface": "const p: {mark(name:string):void; measure(name:string,start?:string,end?:string):void; clearMarks(name?:string):void}=performance; p.mark('x'); p.measure('x'); p.clearMarks();",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(
				test,
				"import {performance} from 'node:perf_hooks'; "+source,
			); lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
		})
	}
}

func TestNodeProcessDeferredSchedulingStaysLoud(test *testing.T) {
	test.Parallel()
	// setTimeout lowers now (library_node_timers_test.go); nextTick still stops.
	for _, source := range []string{"process.nextTick(()=>{});"} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, "import 'node:process'; "+source); lowerSourceError == nil {
				test.Fatal("unsupported host operation silently compiled")
			}
		})
	}
}

func TestNodeProcessPerformanceStructuralBoundaries(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"performance.now=()=>17; console.log(String(performance.now()));",
		"const p:{now:()=>number}=performance; p.now=()=>17; console.log(String(performance.now()));",
		"const p:{mark(name:string,options?:{startTime:number}):void}=performance; p.mark('x',{startTime:0});",
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, "import {performance} from 'node:perf_hooks'; "+source)
			if lowerSourceError == nil {
				test.Fatal("performance mutation/options escaped ABI proof")
			}
		})
	}
}

// stdoutHandleView is the view tsc's sys.ts casts stdout's handle to (sys.ts:1609).
const stdoutHandleView = "import 'node:process'; const handle = (process.stdout as any)._handle as { setBlocking?: (value: boolean) => void; }; "

// setBlocking read off stdout's handle as a value stops by name, wherever the value goes (#5abf5v8):
// Node's needs the handle as its receiver. The origin is followed through casts and const bindings,
// never read off the view type. A .a program refuses the non-null !, so that road is a .ts row.
func TestNodeProcessHandleSetBlockingValueStops(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, extension string }{
		{"bound", "const set = handle.setBlocking; if (set) { set(true); }", ".a"},
		{
			"argument",
			"function run(set?: (value: boolean) => void): void { if (set) { set(true); } } run(handle.setBlocking);",
			".a",
		},
		{
			"returned",
			"function take(): ((value: boolean) => void) | undefined { return handle.setBlocking; } const set = take(); if (set) { set(true); }",
			".a",
		},
		{"optional chain", "const set = handle?.setBlocking; if (set) { set(true); }", ".a"},
		{"destructured", "const { setBlocking } = handle; if (setBlocking) { setBlocking(true); }", ".a"},
		{"element", "const set = handle['setBlocking']; if (set) { set(true); }", ".a"},
		{
			"satisfies and as",
			"const view = (handle satisfies { setBlocking?: (value: boolean) => void; }) as { setBlocking?: (value: boolean) => void; }; const set = view.setBlocking; if (set) { set(true); }",
			".a",
		},
		{"non-null", "const view = handle!; const set = view.setBlocking; if (set) { set(true); }", ".ts"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, stdoutHandleView+row.source, row.extension)
			var missing *NotYet
			if !errors.As(lowerSourceAsError, &missing) || missing.What != stdoutHandleSetBlockingValue {
				test.Fatalf("want the setBlocking value stop, got %v", lowerSourceAsError)
			}
		})
	}
}

// A call's callee and a truthiness test read setBlocking without detaching it, so they still lower. A
// non-null asserted callee, handle.setBlocking!(true), is a callee too, which keeps its object
// (#0bxc4jh); a .a program refuses the !, so it's a .ts row.
func TestNodeProcessHandleSetBlockingCallAndTestLower(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, extension string }{
		{
			"callee",
			"import 'node:process'; const handle = (process.stdout as any)._handle as { setBlocking: (value: boolean) => void; }; handle.setBlocking(true); console.log('after');",
			".a",
		},
		{"if", stdoutHandleView + "if (handle.setBlocking) { console.log('present'); }", ".a"},
		{"and", stdoutHandleView + "if (handle && handle.setBlocking) { console.log('present'); }", ".a"},
		{"not", stdoutHandleView + "if (!handle.setBlocking) { console.log('absent'); }", ".a"},
		{"tsc's guard", stdoutHandleView + "if (handle && handle.setBlocking) { handle.setBlocking(true); }", ".a"},
		{"asserted callee", stdoutHandleView + "if (handle) { handle.setBlocking!(true); }", ".ts"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(test, row.source, row.extension); lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
		})
	}
}
