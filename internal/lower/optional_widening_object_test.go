package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// An object view can hide a field even when its source was a nominal instance.
// Mutant run and restored through a Go overlay: restore optionalWidened's
// non-object source bail. All six refusal pins fail. The five ordinary views,
// including t2, return nil; the spread reaches the library-class spread refusal.
func TestOptionalWideningObjectRefused(test *testing.T) {
	test.Parallel()
	const types = "interface Held { a: string }\ninterface Read { a?: number }\n"
	for _, probe := range []struct {
		name, source, fixed, want string
	}{
		{
			"t2 call",
			types +
				"function keep(x: object): object { return x; }\nconst held: Held = { a: \"text\" };\nconst r: Read = keep(held);\nconsole.log(String((r.a ?? 0) + 1));\n",
			"interface Held { a?: number }\ninterface Read { a?: number }\nfunction keep(x: Held): Held { return x; }\nconst held: Held = { a: 1 };\nconst r: Read = keep(held);\nconsole.log(String((r.a ?? 0) + 1));\n",
			"main.a:5:17: Adamic 0.1 refuses optional property a in Read absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{
			"object local",
			types +
				"const held: Held = { a: \"text\" };\nconst o: object = held;\nconst r: Read = o;\nconsole.log(String((r.a ?? 0) + 1));\n",
			"interface Held { a?: number }\ninterface Read { a?: number }\nconst held: Held = { a: 1 };\nconst o: Held = held;\nconst r: Read = o;\nconsole.log(String((r.a ?? 0) + 1));\n",
			"main.a:5:17: Adamic 0.1 refuses optional property a in Read absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{
			"class through object",
			"interface Read { a?: number }\nclass C { a = \"text\" }\nconst o: object = new C();\nconst r: Read = o;\nconsole.log(String((r.a ?? 0) + 1));\n",
			"interface Read { a?: number }\nclass C { a?: number = 1 }\nconst o: C = new C();\nconst r: Read = o;\nconsole.log(String((r.a ?? 0) + 1));\n",
			"main.a:4:17: Adamic 0.1 refuses optional property a in Read absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{
			"object parameter",
			types +
				"function f(x: object): void {\nconst r: Read = x;\nconsole.log(String((r.a ?? 0) + 1));\n}\nf({ a: \"text\" });\n",
			"interface Held { a?: number }\ninterface Read { a?: number }\nfunction f(x: Held): void {\nconst r: Read = x;\nconsole.log(String((r.a ?? 0) + 1));\n}\nf({ a: 1 });\n",
			"main.a:4:17: Adamic 0.1 refuses optional property a in Read absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{
			"number as string",
			"interface N { a: number }\ninterface S { a?: string }\nconst held: N = { a: 1 };\nconst o: object = held;\nconst r: S = o;\nconsole.log(r.a === undefined ? \"none\" : r.a.toUpperCase());\n",
			"interface N { a?: string }\ninterface S { a?: string }\nconst held: N = { a: \"text\" };\nconst o: N = held;\nconst r: S = o;\nconsole.log(r.a === undefined ? \"none\" : r.a.toUpperCase());\n",
			"main.a:5:14: Adamic 0.1 refuses optional property a in S absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{
			"object spread",
			types +
				"const held: Held = { a: \"text\" };\nconst o: object = held;\nconst s: Read = { ...o };\nconsole.log(String((s.a ?? 0) + 1));\n",
			"interface Held { a?: number }\ninterface Read { a?: number }\nconst held: Held = { a: 1 };\nconst o: Held = held;\nconst s: Read = { ...o };\nconsole.log(String((s.a ?? 0) + 1));\n",
			"main.a:5:19: Adamic 0.1 refuses optional property a in Read absent from structural source object, which can hide fields; declare a on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) || !strings.HasSuffix(lowerSourceError.Error(), probe.want) {
				test.Errorf("got %v, want a refusal ending %q", lowerSourceError, probe.want)
			}
			lowersAndAgreesWithNode(test, probe.fixed)
		})
	}
}

func TestOptionalWideningObjectExemptions(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"undefined spread",
			"interface Read { a?: number }\nfunction f(flag: boolean): void { const s: Read = { ...(flag ? { a: 1 } : undefined) }; console.log(String(s.a)); }\nf(true);\nf(false);\n",
		},
		{
			"readonly class view",
			"interface Read { readonly a?: number }\nclass D { a = 1 }\nconst r: Read = new D();\nconsole.log(String((r.a ?? 0) + 1));\n",
		},
		{
			"optional string brand",
			"type Name = string & { readonly _name?: undefined };\nconst name = 'abc' as Name;\nconsole.log(name.toUpperCase());\n",
		},
		{
			"optional never brand",
			"type Name = string & { readonly _name?: never };\nconst name = 'abc' as Name;\nconsole.log(name.toUpperCase());\nconsole.log(String(name._name));\n",
		},
		{
			"optional number brand",
			"type Count = number & { marker?: undefined };\nconsole.log(String((3 as Count)['marker']));\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNode(test, probe.source)
		})
	}
}

// These original controls are exempt from optional widening, but main does not
// lower them: boolean spreads reach a representation NotYet, and a writable
// optional view of D.a reaches mutable invariance. Check this rule directly so
// those independent stops cannot conceal a newly introduced optional refusal.
func TestOptionalWideningObjectExemptionsBehindOtherStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{
			"boolean spread",
			"interface Read { a?: number }\nfunction f(flag: boolean): void { const s: Read = { ...(flag && { a: 1 }) }; console.log(String(s.a)); }\nf(true);\nf(false);\n",
			"main.a:2:53: stage 0 can't lower spreading a union of differently held members yet",
		},
		{
			"direct class",
			"interface Read { a?: number }\nclass D { a = 1 }\nconst r: Read = new D();\nconsole.log(String((r.a ?? 0) + 1));\n",
			"main.a:3:17: Adamic 0.1 refuses a value of type D seen as Read, which can write number | undefined where number is read; make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			finder, _ := cycleIndexTypes(test, probe.source)
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if refuseOptionalWideningError := finder.lowering.refuseOptionalWidening(
					node,
				); refuseOptionalWideningError != nil {
					test.Fatal(refuseOptionalWideningError)
				}
				return node.ForEachChild(visit)
			}
			finder.lowering.program.Files()[0].AsNode().ForEachChild(visit)
			_, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError == nil || !strings.HasSuffix(lowerSourceError.Error(), probe.want) {
				test.Fatalf("got %v, want the existing stop ending %q", lowerSourceError, probe.want)
			}
		})
	}
}
