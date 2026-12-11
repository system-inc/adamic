package main

import (
	"strings"
	"testing"
)

func TestAdaptVarDeclarationToLet(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name   string
		source string
		want   string
		count  int
	}{
		{
			name:   "plain",
			source: "var value = 1;\nvalue;\n",
			want:   "let value = 1;\nvalue;\n",
			count:  1,
		},
		{
			name:   "two names",
			source: "var left = 1, right = 2;\nleft + right;\n",
			want:   "let left = 1, right = 2;\nleft + right;\n",
			count:  2,
		},
		{
			name:   "redeclaration",
			source: "var value = 1;\nvar value = 2;\n",
			want:   "var value = 1;\nvar value = 2;\n",
		},
		{
			name:   "read before",
			source: "value;\nvar value = 1;\n",
			want:   "value;\nvar value = 1;\n",
		},
		{
			name:   "initializer reads itself",
			source: "var value = value;\n",
			want:   "var value = value;\n",
		},
		{
			name:   "closure above the declarator",
			source: "function read() { return value; }\nvar value = 1;\nread();\n",
			want:   "function read() { return value; }\nvar value = 1;\nread();\n",
		},
		{
			name:   "loop variable captured",
			source: "var fns = [];\nfor (var i = 0; i < 3; i++) { fns.push(function () { return i; }); }\n",
			want:   "let fns = [];\nfor (var i = 0; i < 3; i++) { fns.push(function () { return i; }); }\n",
			count:  1,
		},
		{
			name:   "loop variable not captured",
			source: "var sum = 0;\nfor (var i = 0; i < 3; i++) { sum = sum + i; }\n",
			want:   "let sum = 0;\nfor (let i = 0; i < 3; i++) { sum = sum + i; }\n",
			count:  2,
		},
		{
			name:   "var in loop body captured",
			source: "var fns = [];\nfor (var i = 0; i < 3; i++) { var x = i; fns.push(function () { return x; }); }\n",
			want:   "let fns = [];\nfor (let i = 0; i < 3; i++) { var x = i; fns.push(function () { return x; }); }\n",
			count:  2,
		},
		{
			name:   "var in loop body not captured",
			source: "for (var i = 0; i < 3; i++) { var x = i; x; }\n",
			want:   "for (let i = 0; i < 3; i++) { let x = i; x; }\n",
			count:  2,
		},
		{
			name:   "used after the loop",
			source: "for (var i = 0; i < 3; i++) {}\ni;\n",
			want:   "for (var i = 0; i < 3; i++) {}\ni;\n",
		},
		{
			name:   "block leaks",
			source: "if (true) { var value = 1; }\nvalue;\n",
			want:   "if (true) { var value = 1; }\nvalue;\n",
		},
		{
			name:   "block does not leak",
			source: "if (true) { var value = 1; value; }\n",
			want:   "if (true) { let value = 1; value; }\n",
			count:  1,
		},
		{
			name:   "switch case",
			source: "switch (1) { case 1: var value = 1; break; }\n",
			want:   "switch (1) { case 1: var value = 1; break; }\n",
		},
		{
			name:   "var inside a string",
			source: "var value = 1;\nvar text = \"var value = 2\";\n",
			want:   "let value = 1;\nlet text = \"var value = 2\";\n",
			count:  2,
		},
		{
			name:   "parameter shadow",
			source: "function f(value) { var value = 1; }\n",
			want:   "function f(value) { var value = 1; }\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			got := adaptSource(testCase.source)
			if got.Source != testCase.want {
				test.Fatalf("source\n got %q\nwant %q", got.Source, testCase.want)
			}
			if got.Counts[adaptVarDeclarationToLet] != testCase.count {
				test.Fatalf("count %d, want %d", got.Counts[adaptVarDeclarationToLet], testCase.count)
			}
		})
	}
}

func TestAdaptCallbackParameter(test *testing.T) {
	test.Parallel()
	source := "function callbackfn(val, idx, obj) {\n  return val;\n}\nvar arr = [1, 2, 3];\narr.forEach(callbackfn);\n"
	got := adaptSource(source)
	if !strings.Contains(got.Source, "function callbackfn(val: number, idx: number, obj: number[])") {
		test.Fatalf("annotation missing:\n%s", got.Source)
	}
	if got.Counts[adaptCallbackParameter] != 3 {
		test.Fatalf("count %d", got.Counts[adaptCallbackParameter])
	}
	if strings.Contains(got.Source, "\nvar ") {
		test.Fatalf("var should have become let:\n%s", got.Source)
	}

	conflict := "function callbackfn(val) { return val; }\n[1].forEach(callbackfn);\n[\"a\"].forEach(callbackfn);\n"
	got = adaptSource(conflict)
	if strings.Contains(got.Source, "val:") {
		test.Fatalf("conflicting calls were annotated:\n%s", got.Source)
	}

	unknown := "function callbackfn(val) { return val; }\nvar obj = { 0: 1, length: 1 };\nArray.prototype.forEach.call(obj, callbackfn);\n"
	got = adaptSource(unknown)
	if strings.Contains(got.Source, "val:") {
		test.Fatalf("untyped receiver was annotated:\n%s", got.Source)
	}

	inline := "var arr = [1, 2];\narr.forEach(function (val) { return val; });\n"
	got = adaptSource(inline)
	if strings.Contains(got.Source, "val:") {
		test.Fatalf("inline function was annotated; tsc already types it:\n%s", got.Source)
	}
}

func TestAdaptStrictEq(test *testing.T) {
	test.Parallel()
	got := adaptSource("var value = 1;\nif (value == 1) {}\nif (typeof value == \"number\") {}\nif (value != 2) {}\n")
	if !strings.Contains(got.Source, "value === 1") ||
		!strings.Contains(got.Source, "typeof value === \"number\"") ||
		!strings.Contains(got.Source, "value !== 2") {
		test.Fatalf("missing strict ops:\n%s", got.Source)
	}
	if got.Counts[adaptStrictEq] != 3 {
		test.Fatalf("count %d\n%s", got.Counts[adaptStrictEq], got.Source)
	}
	coerced := adaptSource("var value = 1;\nif (value == \"1\") {}\n")
	if strings.Contains(coerced.Source, "===") {
		test.Fatalf("coercing equality was rewritten:\n%s", coerced.Source)
	}
	chain := adaptSource("var value = 1;\nif (value == 1 == 1) {}\n")
	// The inner comparison is number === number. The outer is boolean == number, which coerces, so it stays.
	if !strings.Contains(chain.Source, "value === 1 == 1") {
		test.Fatalf("chain:\n%s", chain.Source)
	}
}

func TestAdaptThrowError(test *testing.T) {
	test.Parallel()
	got := adaptSource("if (false) { throw new Test262Error(\"nope\"); }\n")
	if !strings.Contains(got.Source, "throw new Error(\"nope\")") {
		test.Fatalf("throw not rewritten:\n%s", got.Source)
	}
	if got.Counts[adaptThrowError] != 1 {
		test.Fatalf("count %d", got.Counts[adaptThrowError])
	}
	kept := adaptSource(
		"try { throw new Test262Error(\"nope\"); } catch (e) { if (e instanceof Test262Error) { throw e; } }\n",
	)
	if !strings.Contains(kept.Source, "throw new Test262Error") {
		test.Fatalf("instanceof test was rewritten:\n%s", kept.Source)
	}
}

func TestClassifyAdapt(test *testing.T) {
	test.Parallel()
	source := "/*---\ndescription: x\n---*/\nvar value = 1;\nassert.sameValue(value == 1, true);\n"
	got := classify("t.js", source, true)
	if got.Skip != "" {
		test.Fatal(got.Skip)
	}
	if got.Adaptations[adaptVarDeclarationToLet] != 1 || got.Adaptations[adaptStrictEq] != 1 {
		test.Fatalf("counts %v", got.Adaptations)
	}
	if strings.Contains(got.Program, "var value") || !strings.Contains(got.Program, "value === 1") {
		test.Fatalf("program was not adapted:\n%s", got.Program)
	}
	plain := classify("t.js", source, false)
	if strings.Contains(plain.Program, "let value") || plain.Adaptations[adaptVarDeclarationToLet] != 0 {
		test.Fatal("adapt off still rewrote var")
	}
}

func TestCrashPath(test *testing.T) {
	test.Parallel()
	got := withCrashPath("built-ins/Array/prototype/sort/x.js", "clang: no newline at end of file")
	want := "built-ins/Array/prototype/sort/x.js: clang: no newline at end of file"
	if got != want {
		test.Fatalf("got %q", got)
	}
}
