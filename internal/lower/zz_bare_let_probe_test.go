package lower

import (
	"strings"
	"testing"
)

// A probe for #6ezcxdk, never for landing: where tsc's allocator cache shapes stop at main.
func TestZZBareLetCacheProbe(t *testing.T) {
	head := "interface Nd { kind: number; pos: number; end: number }\n" +
		"interface Allocator { getNodeConstructor(): new (kind: number, pos: number, end: number) => Nd }\n" +
		functionConstructorHonest +
		"const objectAllocator: Allocator = {\n    getNodeConstructor: () => NodeObject as any,\n};\n"
	fill := "new (NodeConstructor || (NodeConstructor = objectAllocator.getNodeConstructor()))(kind, -1, -1)"
	tail := "console.log(String(first.kind) + ' ' + String(first.pos) + ' ' + String(first.end));\nconsole.log(String(second.kind));\n"
	factory := func(declared string) string {
		return head + "interface Factory { createBaseNode(kind: number): Nd }\n" +
			"function createBaseNodeFactory(): Factory {\n" +
			"    let NodeConstructor: " + declared + ";\n" +
			"    return {\n        createBaseNode,\n    };\n" +
			"    function createBaseNode(kind: number): Nd {\n        return " + fill + ";\n    }\n}\n" +
			"const factory = createBaseNodeFactory();\n" +
			"const first = factory.createBaseNode(7);\nconst second = factory.createBaseNode(9);\n" + tail
	}
	module := func(declared string) string {
		return head + "let NodeConstructor: " + declared + ";\n" +
			"function createBaseNode(kind: number): Nd {\n    return " + fill + ";\n}\n" +
			"const first = createBaseNode(7);\nconst second = createBaseNode(9);\n" + tail
	}
	literal := func(declared string) string {
		return head + "interface Factory { createBaseNode(kind: number): Nd }\n" +
			"let NodeConstructor: " + declared + ";\n" +
			"const parseBaseNodeFactory: Factory = {\n    createBaseNode: kind => " + fill + ",\n};\n" +
			"const first = parseBaseNodeFactory.createBaseNode(7);\nconst second = parseBaseNodeFactory.createBaseNode(9);\n" + tail
	}
	ctor := "new (kind: number, pos: number, end: number) => Nd"
	for _, probe := range []struct{ name, source string }{
		{"p0 module let, | undefined (slice 1's pin)", module("(" + ctor + ") | undefined")},
		{"p1 module let, bare (parser.ts:420)", module(ctor)},
		{"p2 factory-local let, bare (baseNodeFactory.ts:26)", factory(ctor)},
		{"p3 factory-local let, | undefined", factory("(" + ctor + ") | undefined")},
		{"p4 module let, bare, literal arrows (parser.ts:433)", literal(ctor)},
		{"p5 module let, | undefined, literal arrows", literal("(" + ctor + ") | undefined")},
	} {
		_, err := lowerSourceAs(t, probe.source, ".ts")
		words := "lowered"
		if err != nil {
			words = strings.ReplaceAll(err.Error(), "\n", " | ")
		}
		t.Logf("PROBE %s: %s", probe.name, words)
	}
}
