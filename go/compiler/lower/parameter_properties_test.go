package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// Ruling: Adamic.md#classes.parameter-property-views.
func TestParameterPropertiesSoundness(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, reason string }{
		{
			"readonly view",
			"class C { constructor(readonly value: number) {} } const view: {value:number} = new C(1); view.value = 2;",
			"readonly",
		},
		{
			"mutable override",
			"class A {constructor(public value: number|string){}} class B extends A { constructor(public override value: number){ super(value); }}",
			"invariant-mutable",
		},
		{
			"readonly override",
			"class A {constructor(readonly value: number){}} class B extends A { constructor(public override value: number){ super(value); }}",
			"readonly inherited",
		},
		{
			"inherited initializer",
			"function invoke(read:()=>number):number{return read();} class A {constructor(public value:number){}} class B extends A {readonly before=invoke(()=>this.value); constructor(public override value:number){super(1);}} const c=new B(2);",
			"initialized",
		},
		{
			"early default",
			"class C {constructor(readonly x:number, readonly y:number=this.x){}} const c=new C(1);",
			"initialized",
		},
		{
			"field initializer",
			"function invoke(read:()=>number):number{return read();} class C { readonly before = invoke(() => this.value); constructor(readonly value:number){} } const c = new C(1);",
			"initialized",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) || !strings.Contains(lowerSourceError.Error(), probe.reason) {
				test.Fatalf("got %v, want refusal %s", lowerSourceError, probe.reason)
			}
		})
	}
}

func TestParameterPropertyCheckerContracts(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"class C {constructor(readonly value:number){}} const c=new C(1); c.value=2;",
		"class C {constructor(private readonly value:number){}} const c=new C(1); console.log(`${c.value}`);",
		"class C {constructor(protected value:number){}} const c=new C(1); console.log(`${c.value}`);",
	} {
		path := filepath.Join(test.TempDir(), "main.a")
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		_, loadError := load.Load([]string{path})
		var rejected *load.CheckError
		if !errors.As(loadError, &rejected) {
			test.Fatalf("got %v, want checker rejection", loadError)
		}
	}
	lowersAndAgreesWithNode(
		test,
		"class C {constructor(public value:number){}} const c=new C(1); console.log(`${c.value}`); c.value=2; console.log(`${c.value}`);",
	)
}

// Ruling: Adamic.md#classes.unbuilt-constructor-forms.
func TestParameterPropertyCallbackReceiver(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(
		test,
		"class C {constructor(readonly run:(this:C)=>number){} read():number{return this.run();}} function callback(this:C):number{return 1;} const c=new C(callback); console.log(`${c.read()}`);",
	)
	var notYet *NotYet
	if !errors.As(lowerSourceError, &notYet) ||
		!strings.Contains(lowerSourceError.Error(), "this parameter used as a value") {
		test.Fatalf("got %v, want NotYet dynamic receiver", lowerSourceError)
	}
}
