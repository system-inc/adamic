package load

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/appleimports"
	"github.com/system-inc/adamic/internal/tracked"
)

// hostModules is where each host declaration lives under the adamic: namespace, as Adamic ruled it on #za5680j and
// Runtime placed the rest: written here, never read from the prelude, so a declaration the prelude puts in another
// module is caught. A value is imported with import, and a type with import type.
var hostModules = []struct {
	module string
	values []string
	types  []string
}{
	{"adamic:file-system/File", []string{"readTextFile", "writeTextFile", "readDirectory", "fileStatus"}, nil},
	{"adamic:process/Arguments", []string{"programArguments"}, nil},
	{"adamic:process/Panic", []string{"panic"}, nil},
	{"adamic:encoding/Json", []string{"encodeJson", "decodeJson"}, nil},
	{"adamic:text/Utf8", []string{"utf8Length", "utf8At"}, nil},
	{"adamic:memory/Weak", nil, []string{"Weak", "WeakBrand"}},
	{"adamic:concurrency/Parallel", []string{"parallelMap"}, nil},
	{"adamic:bridge/Tsgo", []string{"tsgoProgram", "tsgoQuery", "tsgoTypeParts", "tsgoInspect", "tsgoRelease"}, nil},
	{"adamic:workers/Kv", nil, []string{"KvNamespace"}},
	{"adamic:http/Http", nil, []string{"HttpField", "HttpRequest", "HttpResponse"}},
}

// TestEveryHostDeclarationResolvesFromItsHomeOnly holds each host declaration to its module: imported from there it
// loads, and imported from any other adamic: module the checker says that module has no such export. A declaration
// the prelude moves to the wrong module fails both halves, the first for its home and the second for where it went.
func TestEveryHostDeclarationResolvesFromItsHomeOnly(t *testing.T) {
	t.Parallel()
	var home strings.Builder
	for _, module := range hostModules {
		if len(module.values) > 0 {
			fmt.Fprintf(&home, "import { %s } from '%s';\n", strings.Join(module.values, ", "), module.module)
		}
		if len(module.types) > 0 {
			fmt.Fprintf(&home, "import type { %s } from '%s';\n", strings.Join(module.types, ", "), module.module)
		}
	}
	if _, err := Load(writeProgram(t, [2]string{"main.ts", home.String()})); err != nil {
		t.Fatalf("each declaration imported from its home: %v", err)
	}

	// Every declaration imported from every module that isn't its home, each under a name of its own so no two
	// imports bind one name.
	var elsewhere strings.Builder
	want := []string{}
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
				local := fmt.Sprintf("%s_%d", name, len(want))
				fmt.Fprintf(&elsewhere, "%s { %s as %s } from '%s';\n", keyword, name, local, other.module)
				want = append(want, fmt.Sprintf("'\"%s\"' has no exported member", other.module)+"\x00"+name)
			}
		}
	}
	diagnostics := checkErrors(t, writeProgram(t, [2]string{"main.ts", elsewhere.String()}))
	if len(diagnostics) != len(want) {
		t.Errorf("want %d diagnostics, one for each declaration imported from a module that isn't its home, got %d:\n%s", len(want), len(diagnostics), strings.Join(diagnostics, "\n"))
	}
	for line, expected := range want {
		module, name, _ := strings.Cut(expected, "\x00")
		// Line n of the program is the n-th import, so its diagnostic is the one at main.ts:n.
		at := fmt.Sprintf("/main.ts:%d:", line+1)
		found := false
		for _, diagnostic := range diagnostics {
			// TS2305 says the module has no exported member, and TS2724 the same with a suggestion of a near name.
			if strings.Contains(diagnostic, at) && strings.Contains(diagnostic, module) && strings.Contains(diagnostic, "'"+name+"'") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("line %d: want %s %s, got none", line+1, module, name)
		}
	}
}

// TestRetiredHostModulesAreRefusedByName holds the refusal of each module the adamic: namespace retired (Diagnostics'
// words on #0t7w29t): an import of one says which adamic: module each name it imports lives in, a value import and a
// type import alike, and a name no module declares is said as such; one that names nothing is told the barrel's
// modules, in the prelude's order, or a sibling's one successor; and a side-effect import is told to go.
func TestRetiredHostModulesAreRefusedByName(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name   string
		source string
		want   string
	}{
		{"a value import from the barrel", "import { panic, readTextFile, fileStatus } from 'adamic';\n", ":1:49: error TS2307: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced; import panic from 'adamic:process/Panic', and readTextFile, fileStatus from 'adamic:file-system/File'"},
		{"a type import from the barrel", "import type { Weak } from 'adamic';\n", ":1:27: error TS2307: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced; import Weak from 'adamic:memory/Weak'"},
		{"workers", "import type { KvNamespace } from 'adamic/workers';\n", ":1:34: error TS2307: Adamic 0.1 refuses the module 'adamic/workers', which the adamic: namespace replaced; import KvNamespace from 'adamic:workers/Kv'"},
		{"http", "import type { HttpRequest, HttpResponse } from 'adamic/http';\n", ":1:48: error TS2307: Adamic 0.1 refuses the module 'adamic/http', which the adamic: namespace replaced; import HttpRequest, HttpResponse from 'adamic:http/Http'"},
		{"a name no module declares", "import { readFile } from 'adamic';\n", ":1:26: error TS2307: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced; import readFile, which no adamic: module declares"},
		{"a namespace import of the barrel", "import * as host from 'adamic';\n", ":1:23: error TS2307: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced, and has no barrel; import each name from its own module: 'adamic:file-system/File', 'adamic:process/Arguments', 'adamic:process/Panic', 'adamic:encoding/Json', 'adamic:text/Utf8', 'adamic:memory/Weak', 'adamic:concurrency/Parallel', 'adamic:bridge/Tsgo'"},
		{"an export * of the barrel", "export * from 'adamic';\n", ":1:15: error TS2307: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced, and has no barrel; import each name from its own module: 'adamic:file-system/File', 'adamic:process/Arguments', 'adamic:process/Panic', 'adamic:encoding/Json', 'adamic:text/Utf8', 'adamic:memory/Weak', 'adamic:concurrency/Parallel', 'adamic:bridge/Tsgo'"},
		{"a side-effect import of the barrel", "import 'adamic';\n", ":1:8: error TS2882: Adamic 0.1 refuses the module 'adamic', which the adamic: namespace replaced; it had no effects, so remove the import"},
		{"a namespace import of workers", "import * as workers from 'adamic/workers';\n", ":1:26: error TS2307: Adamic 0.1 refuses the module 'adamic/workers', which the adamic: namespace replaced; import from 'adamic:workers/Kv'"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			paths := writeProgram(t, [2]string{"main.ts", probe.source})
			diagnostics := checkErrors(t, paths)
			if want := paths[0] + probe.want; len(diagnostics) != 1 || diagnostics[0] != want {
				t.Errorf("want exactly %q, got %q", want, diagnostics)
			}
		})
	}
}

// TestNoProgramSourceImportsARetiredModule is the namespace's done-when, held: no Adamic source the repository tracks, a
// .a or a .ts file, names a retired host module in an import, an export, an import type or an import() call. The one
// 'adamic' left is the JavaScript backend's private runtime import, which its output writes
// (internal/javascript/javascript.go, JavaScriptWith) and no source does, so a walk of the sources never meets it
// (Adamic on #za5680j).
func TestNoProgramSourceImportsARetiredModule(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	paths, err := tracked.PathsUnder(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{}
	for _, path := range paths {
		if !strings.HasSuffix(path, ".a") && !strings.HasSuffix(path, ".ts") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		// Only a file that spells a retired module's name can import it, so the rest are never parsed.
		if strings.Contains(string(data), "adamic") {
			texts[path] = string(data)
		}
	}
	if len(texts) == 0 {
		t.Fatal("no tracked source names adamic: the walk read nothing")
	}
	held := func(file string) bool {
		_, found := texts[file]
		return found
	}
	graph := appleimports.New(held, func(file string) (string, error) { return texts[file], nil })
	for path := range texts {
		specifiers, err := graph.Specifiers(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, specifier := range specifiers {
			if _, retired := retiredModules[specifier]; retired {
				t.Errorf("%s imports the retired module '%s'", path, specifier)
			}
		}
	}
}
