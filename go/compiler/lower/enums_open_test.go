package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Ruling: Adamic.md#enums.open-numeric-enums.
func TestNumericEnumsAreOpen(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"whole",
			"enum E { A, B } function numeric(): number { return 42; } const e: E = numeric(); console.log(`${e}`);",
		},
		{
			"member_tags",
			"enum Kind { A, B } interface A { readonly kind: Kind.A; readonly value: string } interface B { readonly kind: Kind.B; readonly value: number } const a: A = { kind: Kind.A, value: 'text' }; function show(value: A | B): void { if(value.kind === Kind.B) { console.log(`${value.value + 1}`); } } show(a);",
		},
		{
			"coalesce",
			"enum Flags { None = 0, A = 1 << 0, B = 1 << 1, Pair = A | B } const map = new Map<string, Flags>(); console.log(`${map.get('high') ?? Flags.None}`);",
		},
		{
			"arithmetic",
			"enum E { A, B } function next(n: number): E { return n + 1; } let e: E = next(40); e++; e += 7; e <<= 1;",
		},
		{"signed_flags", "enum Flags { A = 1 << 31, B = 1 << 0 } const flags: Flags = ~Flags.A | Flags.B;"},
		{"cast", "enum SyntaxKind { First, Last } function kind(n: number): SyntaxKind { return n as SyntaxKind; }"},
		{
			"containers",
			"enum E { A, B } const values: E[] = [E.A]; const numbers: number[] = values; numbers.push(77); const map = new Map<string, E>(); const wide: Map<string, number> = map; wide.set('x', 99);",
		},
		{
			"optional_object",
			"enum E { A, B } function flags(box: { flags: E; other?: { flags: E } }): E { return box.other ? box.flags | box.other.flags : box.flags; }",
		},
		{
			"distinct_enum_tags",
			"enum Kind { A, B } enum Other { X = 5, Y = 6 } interface P { readonly kind: Kind.A; readonly value: string } interface Q { readonly kind: Other.X; readonly value: number } function show(v: P | Q): void { if (v.kind === Other.X) { console.log(`${v.value + 1}`); } else { console.log(v.value); } } show({ kind: Kind.A, value: 'text' }); show({ kind: Other.X, value: 41 });",
		},
		{
			"union_literal_members",
			"enum Kind { Text, Count } enum Flags { None = 0, Dirty = 1 } type Node = { kind: Kind.Text; text: string } | { kind: Kind.Count; count: number }; function numeric(): number { return 5; } function show(node: Node): string { return node.kind === Kind.Count ? `${node.count + 1}` : node.text; } const nodes: Node[] = [{ kind: Kind.Text, text: 'ahra' }, { kind: Kind.Count, count: 41 }]; for (const node of nodes) { console.log(show(node)); } const box: { flags: Flags } = { flags: numeric() }; box.flags += 2; console.log(`${box.flags}`);",
		},
	} {
		test.Log(probe.name)
		observation := "console.log(`${E.A}/${E[0]}`);"
		switch probe.name {
		case "member_tags":
			observation = "console.log(`${a.kind}/${a.value}/${Kind[0]}`);"
		case "coalesce":
			observation = "console.log(`${Flags.None}/${Flags.Pair}/${Flags[3]}`);"
		case "arithmetic":
			observation += "console.log(`${e}`);"
		case "signed_flags":
			observation = "console.log(`${Flags.A}/${flags}/${Flags[1]}`);"
		case "cast":
			observation = "console.log(`${kind(77)}/${SyntaxKind.First}/${SyntaxKind[0]}`);"
		case "containers":
			observation += "console.log(`${values.join(',')}/${map.get('x')}`);"
		case "optional_object":
			observation += "console.log(`${flags({flags:E.A})}/${flags({flags:E.A,other:{flags:E.B}})}`);"
		case "distinct_enum_tags":
			observation = "console.log(`${Other.X}/${Kind[1]}`);"
		case "union_literal_members":
			observation = "console.log(`${Kind.Count}/${Flags[1]}`);"
		}
		lowersAndAgreesWithNode(test, probe.source+observation)
	}
	// A one-member enum's member is the enum's whole type to the checker, but the slot promises its one
	// value, which a tag test trusts, so it's no open slot and a number into it is refused (openEnumSlot,
	// Adamic's ruling on #x2cjvy9, Nov 17). It was the singleton row above.
	if _, lowerSourceError := lowerSource(
		test,
		"enum E { A } function numeric(): number { return 42; } const e: E = numeric(); console.log(`${e}`);",
	); lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), "enum-literal") {
		test.Fatalf("a number into a one-member enum: want the enum-literal refusal, got %v", lowerSourceError)
	}
}

// Ruling: Adamic.md#enums.refused-enum-casts.
func TestStringEnumsStayClosed(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"enum E { A = 'a', B = 'b' } function word(value: string): E { return value as E; }",
		"enum E { A = 'a', B = 'b' } const value: E = 'a' as E;",
	} {
		_, lowerSourceError := lowerSource(test, source)
		var refused *Refused
		if !errors.As(lowerSourceError, &refused) ||
			(!strings.Contains(lowerSourceError.Error(), "enum-members") &&
				!strings.Contains(lowerSourceError.Error(), "no-unchecked-cast")) {
			test.Fatalf("want closed string enum refusal, got %v", lowerSourceError)
		}
	}
}

// Ruling: Adamic.md#enums.member-tag-narrowing.
func TestNumericEnumNeverProof(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source string
		guarded      bool
	}{
		{
			"member",
			"enum E { A, B } const member: E = E.A; switch(member) { case E.A: break; default: { const unreachable: never = member; console.log(`${unreachable}`); } }",
			false,
		},
		{
			"parameter",
			"enum E { A, B } function show(e: E): number { switch(e) { case E.A: return 1; case E.B: return 2; default: { const unreachable: never = e; return 3; } } }",
			true,
		},
		{
			"combination",
			"enum E { A = 1 << 0, B = 1 << 1 } const mask: E = E.A | E.B; switch(mask) { case E.A: break; case E.B: break; default: { const unreachable: never = mask; console.log(`${unreachable}`); } }",
			true,
		},
		{
			"array_read",
			"enum E { A, B } function show(values: E[]): number { if(values[0] === undefined) return 0; if(values[0] === E.A) return 1; if(values[0] === E.B) return 2; const unreachable: never = values[0]; return 3; }",
			true,
		},
		{
			"closed_return",
			"enum E { A, B } enum S { A = 'a' } function show(e: E): S { if (e === E.A) { return S.A; } if (e === E.B) { return S.A; } return e; }",
			true,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			guarded := false
			for _, function := range program.Functions {
				if function.Name == "enum_never" {
					for _, statement := range function.Body {
						if _, ok := statement.(ir.Panic); ok {
							guarded = true
						}
					}
				}
			}
			if guarded != probe.guarded {
				test.Fatalf("guarded %v, want %v", guarded, probe.guarded)
			}
		})
	}
}

// Ruling: Adamic.md#enums.member-specific-annotation.
func TestNumericEnumLiteralPromises(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"member_tag",
			"enum Kind { A, B } interface A { readonly kind: Kind.A; readonly value: string } interface B { readonly kind: Kind.B; readonly value: number } function numeric(): number { return 1; } const a: A = { kind: numeric(), value: 'text' }; function show(value: A | B): void { if (value.kind === Kind.B) { console.log(`${value.value + 1}`); } } show(a);",
		},
		{"narrowed_member", "enum E { A, B } function show(e: E): E.A { if(e === E.B) { return E.A; } return e; }"},
		{
			"plain_literal",
			"enum E { A } function numeric(): number { return 42; } const e: E = numeric(); const zero: 0 = e;",
		},
		{
			"indexed_subset",
			"enum E { A, B, C } function show(values: E[]): E.A | E.B { if(values[0] === undefined || values[0] === E.C) { return E.A; } return values[0]; }",
		},
		{
			"subset_member",
			"enum E { A, B, C } function show(e: E): E.A | E.B { if(e === E.C) { return E.A; } return e; }",
		},
		{
			"open_tag",
			"enum AKind { A } enum BKind { B = 1 } interface A { readonly kind: AKind; readonly value: string } interface B { readonly kind: BKind; readonly value: number } function numeric(): number { return 1; } const a: A = { kind: numeric(), value: 'text' }; function show(value: A | B): void { if (value.kind === BKind.B) { console.log(`${value.value + 1}`); } } show(a);",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) {
				test.Fatalf("want literal-promise refusal, got %v", lowerSourceError)
			}
		})
	}
}
