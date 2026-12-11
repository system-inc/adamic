package lower

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// Ruling: Adamic.md#namespaces.unbuilt-forms.
func TestNamespaceLimitsStayLoud(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, reason string }{
		{"computed enum", "namespace N {enum E {A=Math.floor(2)}}", "computed enum"},
		{"reopened enum", "namespace N {enum E {A} enum E {B=1}}", "merged enum"},
		{"early enum", "namespace N {function read():number{return E.A;} const x=read(); enum E {A}}", "enum before"},
		{
			"mutable object escape",
			"namespace N {export let x=1;} const value=N; value.x=2;",
			"exported variable in a namespace used as a value",
		},
		{
			"object value",
			"namespace N {export const x=1;} const value=N;",
			"exported variable in a namespace used as a value",
		},
		{
			"reflection",
			"namespace N {export const x=1;} console.log(Object.keys(N).join(' '));",
			"exported variable in a namespace used as a value",
		},
		{"reopening", "namespace N {export const x=1;} namespace N {export const y=2;}", "reopened namespace"},
		{
			"function merge escape",
			"function N():number{return 1;} namespace N {export const x=1;} const alias=N;",
			"callable namespace object",
		},
		{"class merge", "class N {} namespace N {export const x=1;}", "merged with a runtime value"},
		{"destructured state", "namespace N {const [x]=[1];}", "destructuring inside a namespace"},
		{"nested object var", "namespace N {var {inner:{x}}={inner:{x:1}};}", "destructuring inside a namespace"},
		{"rest object var", "namespace N {var {x,...rest}={x:1,y:2};}", "destructuring inside a namespace"},
		{"default object var", "namespace N {var {x=1}={x:2};}", "destructuring inside a namespace"},
		{
			"computed member",
			"namespace N {export const x=1;} console.log(`${N['x']}`);",
			"exported variable in a namespace used as a value",
		},
		{
			"replace function",
			"namespace N {export function read():number{return 1;}} N.read=()=>2;",
			"replacing a namespace export",
		},
		{
			"replace function by an array pattern",
			"namespace N {export function read():number{return 1;}} [N.read]=[()=>2];",
			"replacing a namespace export",
		},
		{
			"replace function by an object pattern",
			"namespace N {export function read():number{return 1;}} ({read:N.read}={read:()=>2});",
			"replacing a namespace export",
		},
		{
			"replace function in a for-of head",
			"namespace N {export function read():number{return 1;}} for(N.read of [()=>2]){}",
			"replacing a namespace export",
		},
		{
			"replace function through parentheses",
			"namespace N {export function read():number{return 1;}} (N.read)=()=>2;",
			"replacing a namespace export",
		},
		{
			"replace function through as",
			"namespace N {export function read():number{return 1;}} (N.read as ()=>number)=()=>2;",
			"replacing a namespace export",
		},
		{
			"replace function through as in an array pattern",
			"namespace N {export function read():number{return 1;}} [N.read as ()=>number]=[()=>2];",
			"replacing a namespace export",
		},
		{
			"replace function through satisfies",
			"namespace N {export function read():number{return 1;}} (N.read satisfies ()=>number)=()=>2;",
			"replacing a namespace export",
		},
		{
			"replace function by compound assignment",
			"namespace N {export function read():number{return 1;}} N.read||=()=>2;",
			"replacing a namespace export",
		},
		{
			"early call",
			"function early():number{return N.x;} const x=early(); namespace N {export const x=1;}",
			"namespace read before runtime initialization",
		},
		{
			"early read",
			"const x=N.read; namespace N {export function read():number{return 1;}}",
			"namespace read before",
		},
		{"block var", "namespace N {if(true){var x=1;}}", "var inside namespace control flow"},
		{
			"nested early read",
			"namespace N {const x=Inner.read; export namespace Inner {export function read():number{return 1;}}}",
			"namespace read before",
		},
		{
			"explicit receiver",
			"namespace N {export const x=1; export function read(this:{readonly x:number}):number{return 1;}}",
			"explicit namespace-function",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			extension := ".a"
			if probe.name == "class merge" {
				extension = ".ts"
			}
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(lowerSourceAsError.Error(), probe.reason) {
				test.Fatalf("got %v, want NotYet %s", lowerSourceAsError, probe.reason)
			}
		})
	}
}

// Ruling: Adamic.md#namespaces.function-using-this.
func TestNamespaceReceiverRefusal(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(
		test,
		"namespace N {export function read(this:{readonly x:number}):number{return this.x;}}",
	)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(lowerSourceError.Error(), "different receivers") {
		test.Fatalf("got %v", lowerSourceError)
	}
}

func TestNamespaceTypesErase(test *testing.T) {
	test.Parallel()
	// Behavior cannot observe erased type-only namespace bindings.
	program := lowersAndAgreesWithNode(
		test,
		"namespace N {export interface Box {readonly x:number;} export namespace Inner {export type Number=number;}} const value:N.Box={x:7}; const x:N.Inner.Number=value.x; console.log(`${x}`);",
	)
	for _, local := range program.Locals {
		if local.Name == "N" || local.Name == "Inner" {
			test.Fatal("type namespace made a binding")
		}
	}
}

// tsc's tracing escape, a namespace exporting only functions read as a value, lowers to one object and
// agrees with Node (#67jk7wq). Its private enum and state aren't on the object.
func TestTracingNamespaceEscapeLowers(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("testdata/namespaces_notyet/tracing_escape.a")
	if readError != nil {
		test.Fatal(readError)
	}
	lowersAndAgreesWithNode(test, string(source))
}

func TestDebugNamespaceMergedCapabilities(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, reason string }{
		{"debug_log.a", ""},
		{"class_merge.a", "a namespace declaration merged into class Logger, adding member level"},
		{"debug_class.a", ""},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile("testdata/namespaces_notyet/" + testCase.name)
			if readError != nil {
				test.Fatal(readError)
			}
			if testCase.reason == "" {
				lowersAndAgreesWithNode(test, string(source))
				return
			}
			_, lowerSourceError := lowerSource(test, string(source))
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) || !strings.Contains(lowerSourceError.Error(), testCase.reason) {
				test.Fatalf("got %v, want Refused %s", lowerSourceError, testCase.reason)
			}
		})
	}
}

func TestNamespaceReturnedAssignmentLimits(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"namespace N {let text=''; export function set():string{return text='built'.repeat(2);}}",
		"namespace N {let optional:number|undefined; export function set():number{return optional=1;}}",
	} {
		_, lowerSourceError := lowerSource(test, source)
		var notYet *NotYet
		if !errors.As(lowerSourceError, &notYet) ||
			!strings.Contains(lowerSourceError.Error(), "only scalar singleton assignment is proven") {
			test.Fatalf("got %v, want the scalar returned-assignment boundary", lowerSourceError)
		}
	}
}

// Ruling: Adamic.md#namespaces.premature-read.
func TestNamespaceInitializationReachability(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"direct", "helper", "cycle"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile("testdata/namespaces_notyet/reaching_" + name + ".a")
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceError := lowerSource(test, string(source))
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) ||
				!strings.Contains(lowerSourceError.Error(), "through a reachable call") {
				test.Fatalf("reaching call lost its initialization refusal: %v", lowerSourceError)
			}
		})
	}
}

func TestNamespaceClosedCallGraphEdges(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"function read():boolean{return N.x;} class C {static readonly x=read();} namespace N {export let x=false;}",
		"function read():boolean{return N.x;} const alias=read; alias(); namespace N {export let x=false;}",
		"function read():boolean{return N.x;} [1].map(read); namespace N {export let x=false;}",
		"function read(x:boolean=N.x):boolean{return x;} read(); namespace N {export let x=false;}",
		"function one(x:boolean):boolean{return x ? two(false) : N.x;} function two(x:boolean):boolean{return one(x);} one(true); namespace N {export let x=false;}",
	} {
		_, lowerSourceError := lowerSource(test, source)
		var notYet *NotYet
		if !errors.As(lowerSourceError, &notYet) ||
			!strings.Contains(lowerSourceError.Error(), "through a reachable call") {
			test.Fatalf("got %v", lowerSourceError)
		}
	}
}

// Ruling: Adamic.md#library.never-keyed-maps.
func TestEmptyNeverMapCannotGainWritableInhabitants(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(
		test,
		"const empty = new Map<never, never>(); const wide: Map<string, number> = empty; wide.set('x', 1);",
	)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) {
		test.Fatalf("got %v, want invariant mutable view refused", lowerSourceError)
	}
}
