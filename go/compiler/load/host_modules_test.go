package load

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

type hostModule struct {
	module string
	values []string
	types  []string
}

// hostModules is where each host declaration lives under the adamic: namespace, as Adamic ruled it on
// #za5680j and Runtime placed the rest: written here, never read from the prelude, so a declaration the
// prelude puts in another module is caught. A value is imported with import, and a type with import type.
var hostModules = []hostModule{
	{
		module: "adamic:file-system/File",
		values: []string{"File", "readDirectory", "fileStatus"},
	},
	{module: "adamic:process/Arguments", values: []string{"programArguments"}},
	{module: "adamic:process/Panic", values: []string{"panic"}},
	{module: "adamic:serialization/Json", values: []string{"encodeJson", "decodeJson"}},
	{module: "adamic:encoding/Utf8", values: []string{"utf8ByteLength", "utf8At"}},
	{module: "adamic:memory/Weak", types: []string{"Weak", "WeakBrand"}},
	{module: "adamic:concurrency/Parallel", values: []string{"parallelMap"}},
	{
		module: "adamic:bridge/Tsgo",
		values: []string{"tsgoProgram", "tsgoQuery", "tsgoTypeParts", "tsgoInspect", "tsgoRelease"},
	},
	{module: "adamic:workers/Kv", types: []string{"KvNamespace"}},
	{module: "adamic:protocols/http/HttpServer", types: []string{"HttpField", "HttpRequest", "HttpResponse"}},
}

// Each host declaration imports from its module and loads. Imported from any other adamic: module, the
// checker says that module has no such export. A declaration the prelude moves to the wrong module fails
// both halves, the first for its home and the second for where it went.
func TestEveryHostDeclarationResolvesFromItsHomeOnly(test *testing.T) {
	test.Parallel()
	var home strings.Builder
	for _, module := range hostModules {
		if len(module.values) > 0 {
			fmt.Fprintf(&home, "import { %s } from '%s';\n", strings.Join(module.values, ", "), module.module)
		}
		if len(module.types) > 0 {
			fmt.Fprintf(&home, "import type { %s } from '%s';\n", strings.Join(module.types, ", "), module.module)
		}
	}
	if _, loadError := Load(writeProgram(test, [2]string{"main.ts", home.String()})); loadError != nil {
		test.Fatalf("each declaration imported from its home: %v", loadError)
	}

	// Every declaration imported from every module that isn't its home, each under a name of its own so
	// no two imports bind one name. Line n of the program is the n-th import.
	type wrongImport struct{ module, name string }
	var elsewhere strings.Builder
	wanted := []wrongImport{}
	for _, owner := range hostModules {
		for index, name := range slices.Concat(owner.values, owner.types) {
			keyword := "import"
			if index >= len(owner.values) {
				keyword = "import type"
			}
			for _, other := range hostModules {
				if other.module == owner.module {
					continue
				}
				local := fmt.Sprintf("%s_%d", name, len(wanted))
				fmt.Fprintf(&elsewhere, "%s { %s as %s } from '%s';\n", keyword, name, local, other.module)
				wanted = append(wanted, wrongImport{module: other.module, name: name})
			}
		}
	}
	diagnostics := checkErrors(test, writeProgram(test, [2]string{"main.ts", elsewhere.String()}))
	if len(diagnostics) != len(wanted) {
		test.Errorf(
			"want %d diagnostics, one for each import from a module that isn't the name's home, got %d:\n%s",
			len(wanted),
			len(diagnostics),
			strings.Join(diagnostics, "\n"),
		)
	}
	for line, want := range wanted {
		at := fmt.Sprintf("/main.ts:%d:", line+1)
		module := fmt.Sprintf("'\"%s\"' has no exported member", want.module)
		// TS2305 says the module has no exported member, and TS2724 the same with a near name.
		found := slices.ContainsFunc(diagnostics, func(diagnostic string) bool {
			return strings.Contains(diagnostic, at) &&
				strings.Contains(diagnostic, module) &&
				strings.Contains(diagnostic, "'"+want.name+"'")
		})
		if !found {
			test.Errorf("line %d: want %s %s, got none", line+1, module, want.name)
		}
	}
}

// Each module the adamic: namespace retired is refused in Diagnostics' words (#0t7w29t). An import says
// which adamic: module each name it imports lives in, a value import and a type import alike, and a name
// no module declares is said as such. One that names nothing is told the barrel's modules, in the
// prelude's order, or a sibling's one successor. A side-effect import is told to go.
func TestRetiredHostModulesAreRefusedByName(test *testing.T) {
	test.Parallel()
	refused := func(module string) string {
		return "Adamic 0.1 refuses the module '" + module + "', which the adamic: namespace replaced"
	}
	barrel := ", and has no barrel; import each name from its own module: " +
		"'adamic:file-system/File', 'adamic:process/Arguments', 'adamic:process/Panic', " +
		"'adamic:serialization/Json', 'adamic:encoding/Utf8', 'adamic:memory/Weak', " +
		"'adamic:concurrency/Parallel', 'adamic:bridge/Tsgo'"
	for _, probe := range []struct{ name, source, at, want string }{
		{
			name:   "a value import from the barrel",
			source: "import { panic, File, fileStatus } from 'adamic';\n",
			at:     ":1:41: error TS2307: ",
			want: refused("adamic") + "; import panic from 'adamic:process/Panic', " +
				"and File, fileStatus from 'adamic:file-system/File'",
		},
		{
			name:   "the functions File's members replaced",
			source: "import { readTextFile, writeTextFile, File } from 'adamic';\n",
			at:     ":1:51: error TS2307: ",
			want: refused("adamic") + "; import File from 'adamic:file-system/File'" +
				"; readTextFile is now File.readText, and writeTextFile is now File.write",
		},
		{
			name:   "a function the barrel's split renamed",
			source: "import { utf8Length } from 'adamic';\n",
			at:     ":1:28: error TS2307: ",
			want: refused("adamic") + "; import utf8ByteLength from 'adamic:encoding/Utf8'" +
				"; utf8Length is now utf8ByteLength",
		},
		{
			name:   "a type import from the barrel",
			source: "import type { Weak } from 'adamic';\n",
			at:     ":1:27: error TS2307: ",
			want:   refused("adamic") + "; import Weak from 'adamic:memory/Weak'",
		},
		{
			name:   "workers",
			source: "import type { KvNamespace } from 'adamic/workers';\n",
			at:     ":1:34: error TS2307: ",
			want:   refused("adamic/workers") + "; import KvNamespace from 'adamic:workers/Kv'",
		},
		{
			name:   "http",
			source: "import type { HttpRequest, HttpResponse } from 'adamic/http';\n",
			at:     ":1:48: error TS2307: ",
			want:   refused("adamic/http") + "; import HttpRequest, HttpResponse from 'adamic:protocols/http/HttpServer'",
		},
		{
			name:   "a name no module declares",
			source: "import { readFile } from 'adamic';\n",
			at:     ":1:26: error TS2307: ",
			want:   refused("adamic") + "; import readFile, which no adamic: module declares",
		},
		{
			name:   "a namespace import of the barrel",
			source: "import * as host from 'adamic';\n",
			at:     ":1:23: error TS2307: ",
			want:   refused("adamic") + barrel,
		},
		{
			name:   "an export * of the barrel",
			source: "export * from 'adamic';\n",
			at:     ":1:15: error TS2307: ",
			want:   refused("adamic") + barrel,
		},
		{
			name:   "a side-effect import of the barrel",
			source: "import 'adamic';\n",
			at:     ":1:8: error TS2882: ",
			want:   refused("adamic") + "; it had no effects, so remove the import",
		},
		{
			name:   "a namespace import of workers",
			source: "import * as workers from 'adamic/workers';\n",
			at:     ":1:26: error TS2307: ",
			want:   refused("adamic/workers") + "; import from 'adamic:workers/Kv'",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			paths := writeProgram(test, [2]string{"main.ts", probe.source})
			diagnostics := checkErrors(test, paths)
			want := paths[0] + probe.at + probe.want
			if len(diagnostics) != 1 || diagnostics[0] != want {
				test.Errorf("want exactly %q, got %q", want, diagnostics)
			}
		})
	}
}
