package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// The fixes the claim's refusals give, as the ruling words them (docs/rulings.md, Modules; #8pmeaj0).
const (
	hostImportFix       = "rename it `.ts`, or use `adamic:<area>/<Module>`"
	typeScriptImportFix = "a `.a` can't import a `.ts`; rename the importer `.ts` or make the import `.a`"
	otherFileImportFix  = "a `.a` imports only `.a` files, `'adamic'` and `adamic:` modules; rename the importer `.ts` or make the import `.a`"
)

// extensionClaimOf writes modules to one directory and runs extensionClaimRefusal over entry alone, so each row
// reads one file's judgment, apart from the program's other files and the lowering around it.
func extensionClaimOf(t *testing.T, entry string, modules map[string]string) error {
	t.Helper()
	return extensionClaimUnder(t, entry, modules, grandfatheredClaims())
}

// extensionClaimUnder is extensionClaimOf with the grandfathered texts' hashes given (extensionClaimRefusalUnder).
func extensionClaimUnder(t *testing.T, entry string, modules map[string]string, grandfathered map[string]bool) error {
	t.Helper()
	directory := t.TempDir()
	for name, source := range modules {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program, err := load.Load([]string{filepath.Join(directory, entry)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	t.Cleanup(release)
	return (&lowering{program: program, checker: checked}).extensionClaimRefusalUnder(program.Files()[0], grandfathered)
}

// Each form that names a module counts in a .a, and each is refused at its specifier with the fix for how it breaks
// the claim: a module Node declares, by node: or bare, a .ts or a file of another kind. A require() is never resolved
// in a TypeScript file, so it's Node's. Mutants (extension_claim.mutants.md): each of importSpecifier's arms dropped,
// and each refusal of extensionClaimBreak and moduleClaimBreak made importKept; a row goes red for each.
func TestAnAdamicFileImportsOnlyWhatIsProven(t *testing.T) {
	t.Parallel()
	legacy := "export const legacy: string = 'legacy';\n"
	for _, row := range []struct {
		name    string
		modules map[string]string
		where   string
		what    string
		fix     string
	}{
		{"static", map[string]string{"main.a": "import { join } from \"node:path\";\nconsole.log(join('a', 'b'));\n"}, "main.a:1:22", "an import of \"node:path\" in a .a file", hostImportFix},
		{"bare", map[string]string{"main.a": "import \"node:path\";\nconsole.log('bare');\n"}, "main.a:1:8", "an import of \"node:path\" in a .a file", hostImportFix},
		{"type only", map[string]string{"main.a": "import type { ParsedPath } from \"node:path\";\nconst parsed: ParsedPath | undefined = undefined;\nconsole.log(parsed === undefined ? 'none' : 'parsed');\n"}, "main.a:1:33", "an import of \"node:path\" in a .a file", hostImportFix},
		{"re-export", map[string]string{"main.a": "export { join } from \"node:path\";\nconsole.log('re-export');\n"}, "main.a:1:22", "an import of \"node:path\" in a .a file", hostImportFix},
		{"type re-export", map[string]string{"main.a": "export type { ParsedPath } from \"node:path\";\nconsole.log('type re-export');\n"}, "main.a:1:33", "an import of \"node:path\" in a .a file", hostImportFix},
		{"import-equals", map[string]string{"main.a": "import type legacy = require(\"./legacy.ts\");\nconsole.log('import-equals');\n", "legacy.ts": legacy}, "main.a:1:30", "an import of \"./legacy.ts\" in a .a file", typeScriptImportFix},
		{"dynamic import", map[string]string{"main.a": "const loaded: Promise<unknown> = import(\"./legacy.ts\");\nconsole.log(typeof loaded);\n", "legacy.ts": legacy}, "main.a:1:41", "an import of \"./legacy.ts\" in a .a file", typeScriptImportFix},
		// Load gives a program Node's declarations only when a file imports a node: module (load.UsesNodeModules), so
		// the node:path import after it lets the bare fs resolve to Node's fs, where the claim judges it.
		{"a bare Node builtin", map[string]string{"main.a": "import { readFileSync } from \"fs\";\nimport { join } from \"node:path\";\nconsole.log(typeof readFileSync + join('a', 'b'));\n"}, "main.a:1:30", "an import of \"fs\" in a .a file", hostImportFix},
		{"require", map[string]string{"main.a": "const path: unknown = require(\"node:path\");\nconsole.log(typeof path);\n"}, "main.a:1:31", "an import of \"node:path\" in a .a file", hostImportFix},
		{"a .js naming a .ts", map[string]string{"main.a": "import { legacy } from \"./legacy.js\";\nconsole.log(legacy);\n", "legacy.ts": legacy}, "main.a:1:24", "an import of \"./legacy.js\" in a .a file", otherFileImportFix},
		{"the first in source order", map[string]string{"main.a": "import { shared } from \"./shared.a\";\nimport { legacy } from \"./legacy.ts\";\nimport { join } from \"node:path\";\nconsole.log(join(shared, legacy));\n", "shared.a": "export const shared: string = 'shared';\n", "legacy.ts": legacy}, "main.a:2:24", "an import of \"./legacy.ts\" in a .a file", typeScriptImportFix},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := extensionClaimOf(t, "main.a", row.modules)
			var refused *Refused
			if !errors.As(err, &refused) || filepath.Base(refused.Where) != row.where || refused.What != row.what || refused.Fix != row.fix {
				t.Fatalf("got %v, want %s: Adamic 0.1 refuses %s; %s", err, row.where, row.what, row.fix)
			}
		})
	}
}

// What a .a may import, it imports: Adamic's surface, adamic/http here, and a .a file with its extension.
// A .ts imports anything else, node: and a .js naming a .ts among them, as tsc's own source does. Mutant: the
// relative .a arm of extensionClaimBreak dropped, and the .a row goes red.
func TestWhatEachExtensionMayImportIsKept(t *testing.T) {
	t.Parallel()
	shared := "export const shared: string = 'shared';\n"
	for _, row := range []struct {
		name    string
		entry   string
		modules map[string]string
	}{
		{"a .a imports adamic/http and a .a", "main.a", map[string]string{"main.a": "import type { HttpField } from \"adamic/http\";\nimport { shared } from \"./shared.a\";\nconst field: HttpField = { name: shared, value: 'b' };\nconsole.log(field.name);\n", "shared.a": shared}},
		{"a .ts imports node: and a .a", "main.ts", map[string]string{"main.ts": "import { join } from \"node:path\";\nimport { shared } from \"./shared.a\";\nconsole.log(join(shared, 'b'));\n", "shared.a": shared}},
		{"a .ts imports a .js naming a .ts", "main.ts", map[string]string{"main.ts": "import { legacy } from \"./legacy.js\";\nconsole.log(legacy);\n", "legacy.ts": "export const legacy: string = 'legacy';\n"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if err := extensionClaimOf(t, row.entry, row.modules); err != nil {
				t.Fatalf("got %v, want no refusal", err)
			}
		})
	}
}

// An import("x") type names its module as an import type does, and tsc resolves it the same way, so in a .a it is
// judged by the claim: a Node module's in the node: words, a .ts's in the .ts words, each at its string, while a .ts
// writing the same is kept. Mutant (extension_claim.mutants.md): importSpecifier's ImportType case dropped, and the
// .a rows go red.
func TestAnImportTypeIsJudgedByTheClaim(t *testing.T) {
	t.Parallel()
	legacy := "export const legacy: string = 'legacy';\n"
	hostType := "type P = import(\"node:path\").ParsedPath;\nconst parsed: P | undefined = undefined;\nconsole.log(parsed === undefined ? 'none' : 'parsed');\n"
	typeScriptType := "const legacyModule: typeof import(\"./legacy.ts\") | undefined = undefined;\nconsole.log(legacyModule === undefined ? 'none' : 'some');\n"
	for _, row := range []struct {
		name    string
		entry   string
		modules map[string]string
		where   string
		fix     string
	}{
		{"a Node module's type in a .a", "main.a", map[string]string{"main.a": hostType}, "main.a:1:17", hostImportFix},
		{"typeof a .ts in a .a", "main.a", map[string]string{"main.a": typeScriptType, "legacy.ts": legacy}, "main.a:1:35", typeScriptImportFix},
		{"a Node module's type in a .ts", "main.ts", map[string]string{"main.ts": hostType}, "", ""},
		{"typeof a .ts in a .ts", "main.ts", map[string]string{"main.ts": typeScriptType, "legacy.ts": legacy}, "", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := extensionClaimOf(t, row.entry, row.modules)
			if row.where == "" {
				if err != nil {
					t.Fatalf("got %v, want it kept", err)
				}
				return
			}
			var refused *Refused
			if !errors.As(err, &refused) || filepath.Base(refused.Where) != row.where || refused.Fix != row.fix {
				t.Fatalf("got %v, want %s refused with %s", err, row.where, row.fix)
			}
		})
	}
}

// A relative import with no extension is refused in a .ts as in a .a, naming the file the checker resolved it to, as
// a directory's index file when it named a directory. Mutant: extensionClaimBreak's extensionless arm made importKept,
// and every row goes red.
func TestEveryRelativeImportCarriesItsFilesExtension(t *testing.T) {
	t.Parallel()
	legacy := "export const legacy: string = 'legacy';\n"
	for _, row := range []struct {
		name    string
		entry   string
		modules map[string]string
		where   string
		fix     string
	}{
		{"in a .ts", "main.ts", map[string]string{"main.ts": "import { legacy } from \"./legacy\";\nconsole.log(legacy);\n", "legacy.ts": legacy}, "main.ts:1:24", "every relative import must carry its file's extension: write \"./legacy.ts\""},
		{"in a .a", "main.a", map[string]string{"main.a": "import { legacy } from \"./legacy\";\nconsole.log(legacy);\n", "legacy.ts": legacy}, "main.a:1:24", "every relative import must carry its file's extension: write \"./legacy.ts\""},
		{"a directory", "main.ts", map[string]string{"main.ts": "export { legacy } from \"./\";\nconsole.log('directory');\n", "index.ts": legacy}, "main.ts:1:24", "every relative import must carry its file's extension: write \"./index.ts\""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := extensionClaimOf(t, row.entry, row.modules)
			var refused *Refused
			if !errors.As(err, &refused) || filepath.Base(refused.Where) != row.where || refused.Fix != row.fix {
				t.Fatalf("got %v, want %s: ...; %s", err, row.where, row.fix)
			}
		})
	}
}

// How each specifier breaks the claim of the file importing it, as far as its spelling says: a .a's import of a
// module by name is importModule whatever its name, adamic and adamic: among them, for moduleClaimBreak to judge by
// what it resolves to, and a dot in a directory's name is no extension.
func TestExtensionClaimBreakReadsTheSpecifier(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		claimed   bool
		specifier string
		want      importBreak
	}{
		{true, "adamic", importModule},
		{true, "adamic:file-system/File", importModule},
		{true, "adamic/http", importModule},
		{true, "adamic-impostor", importModule},
		{true, "./x.a", importKept},
		{true, "../area/x.a", importKept},
		{true, "node:fs", importModule},
		{true, "fs", importModule},
		{true, "./x.ts", importTypeScript},
		{true, "./x.d.ts", importTypeScript},
		{true, "./x.tsx", importTypeScript},
		{true, "./x.mts", importTypeScript},
		{true, "./x.cts", importTypeScript},
		{true, "./x.js", importOtherFile},
		{true, "./x.json", importOtherFile},
		{true, "./x", importExtensionless},
		{true, "./area.v2/x", importExtensionless},
		{true, ".", importExtensionless},
		{true, "..", importExtensionless},
		{true, "./", importExtensionless},
		{false, "node:fs", importKept},
		{false, "typescript", importKept},
		{false, "./x.ts", importKept},
		{false, "./x.js", importKept},
		{false, "./x.a", importKept},
		{false, "./x", importExtensionless},
		{false, "../x/", importExtensionless},
	} {
		if got := extensionClaimBreak(row.claimed, row.specifier); got != row.want {
			t.Errorf("extensionClaimBreak(%v, %q): got %d, want %d", row.claimed, row.specifier, got, row.want)
		}
	}
}

// Lower judges the claim, so it refuses a .a's node: import with the claim's words. Mutant: lowerWithElementKey's
// extensionClaims call dropped, and this goes red, with every Lower row below and the conformance cases
// a_imports_node.a, a_imports_ts.a and extensionless.ts.
func TestLowerRefusesAnAdamicFilesNodeImport(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, "import { join } from \"node:path\";\nconsole.log(join('a', 'b'));\n")
	var refused *Refused
	if !errors.As(err, &refused) || filepath.Base(refused.Where) != "main.a:1:22" || refused.Fix != hostImportFix {
		t.Fatalf("got %v, want main.a:1:22 refused with %s", err, hostImportFix)
	}
}

// A first-link lowering names every import that breaks the claim, each its own row trapping its statement, and judges
// on past each: the second import is found once the first's statement is trapped. Mutants: extensionClaims judging
// a first-link lowering as any other (its firstLinkTraps test made false), and the lowering stops at the first;
// extensionClaimRefusal's walk not passing over a trapped unit, and the second row is the first import's again, with
// no unit.
func TestFirstLinkNamesEveryImportThatBreaksTheClaim(t *testing.T) {
	t.Parallel()
	program, err := lowerFirstLink(t, "import { join } from \"node:path\";\nimport type { ParsedPath } from \"node:path\";\nconsole.log(join('a', 'b'));\n", true)
	if err != nil {
		t.Fatal(err)
	}
	var sites []string
	for _, row := range program.Traps {
		if row.Kind == "Refused" && row.Phase == "Refusal" && row.Fix == hostImportFix {
			if row.Unit == "" {
				t.Errorf("row %+v traps no unit", row)
			}
			sites = append(sites, filepath.Base(row.Site))
		}
	}
	if len(sites) != 2 || sites[0] != "main.a:1:22" || sites[1] != "main.a:2:33" {
		t.Fatalf("claim rows at %v, want main.a:1:22 and main.a:2:33 (every trap: %+v)", sites, program.Traps)
	}
}

// A .a that only an import type reaches is judged as the entry is: moduleOrder's runnable modules leave it out, so
// refuse never met it, but it is in the program, and its node: import is refused. Mutant: extensionClaims over
// l.program.Files(), the entry alone, and this goes red, with TestADynamicImportInAnAdamicFileIsRefusedFirst.
func TestAnAdamicFileReachedOnlyByTypeIsJudged(t *testing.T) {
	t.Parallel()
	_, err := lowerModules(t, map[string]string{
		"main.ts": "import type { Shape } from \"./shape.a\";\nconst shape: Shape = { side: 1 };\nconsole.log(shape.side.toFixed(0));\n",
		"shape.a": "import { join } from \"node:path\";\nexport interface Shape { readonly side: number; }\nexport const joined: string = join('a', 'b');\n",
	})
	var refused *Refused
	if !errors.As(err, &refused) || filepath.Base(refused.Where) != "shape.a:1:22" || refused.Fix != hostImportFix {
		t.Fatalf("got %v, want shape.a:1:22 refused with %s", err, hostImportFix)
	}
}

// A .a's import() of a .ts is refused, not met first by moduleOrder's NotYet for a dynamic import(): a refusal is a
// promise, so the claim is judged before any step that can stop. Mutant: extensionClaims called after moduleOrder,
// and this reads the NotYet.
func TestADynamicImportInAnAdamicFileIsRefusedFirst(t *testing.T) {
	t.Parallel()
	_, err := lowerModules(t, map[string]string{
		"main.ts":   "import { loaded } from \"./start.a\";\nconsole.log(typeof loaded);\n",
		"start.a":   "export const loaded: Promise<unknown> = import(\"./legacy.ts\");\n",
		"legacy.ts": "export const legacy: string = 'legacy';\n",
	})
	var refused *Refused
	if !errors.As(err, &refused) || filepath.Base(refused.Where) != "start.a:1:48" || refused.Fix != typeScriptImportFix {
		t.Fatalf("got %v, want start.a:1:48 refused with %s", err, typeScriptImportFix)
	}
}

// lowerTree lowers a program of modules, each written at its slash-separated path under one directory, from entry.
func lowerTree(t *testing.T, entry string, modules map[string]string) error {
	t.Helper()
	directory := t.TempDir()
	for name, source := range modules {
		file := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program, err := load.Load([]string{filepath.Join(directory, filepath.FromSlash(entry))})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	_, err = Lower(context.Background(), program)
	return err
}

// A copy of a grandfathered file's exact bytes passes rule 1 at any path and under any name, as harnesses lower
// copies, and the same file with one byte changed is refused, since the list holds a text's hash and not a path.
// internal/oracle/testdata/node_process_tmpdir.a is listed and imports node:os. Mutants (extension_claim.mutants.md):
// the list read as paths and the exemption looked up by the module's name, and the copy row goes red; the list read
// as empty, and the copy row goes red.
func TestAGrandfatheredFileIsAdmittedByItsBytes(t *testing.T) {
	t.Parallel()
	// Reads: internal/oracle/testdata/node_process_tmpdir.a
	listed, err := os.ReadFile("../oracle/testdata/node_process_tmpdir.a")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("copy", func(t *testing.T) {
		t.Parallel()
		if err := extensionClaimOf(t, "copied.a", map[string]string{"copied.a": string(listed)}); err != nil {
			t.Fatalf("got %v, want a copy of a listed file's bytes admitted", err)
		}
	})
	t.Run("one byte changed", func(t *testing.T) {
		t.Parallel()
		// The last byte, the newline after console.log(...);, made a space: the same program, another text.
		changed := string(listed[:len(listed)-1]) + " "
		err := extensionClaimOf(t, "copied.a", map[string]string{"copied.a": changed})
		var refused *Refused
		if !errors.As(err, &refused) || filepath.Base(refused.Where) != "copied.a:1:24" || refused.Fix != hostImportFix {
			t.Fatalf("got %v, want copied.a:1:24 refused with %s", err, hostImportFix)
		}
	})
}

// The grandfather list passes over rule 1 alone: a grandfathered .a's relative import with no extension is refused as
// any file's is. The text is grandfathered by its own hash, given through extensionClaimRefusalUnder, since a listed
// file with an extensionless import added would no longer hash to its line. Its node: import comes first, so the
// grandfathered row's refusal at line 2 shows rule 1 passed over line 1. Mutant (extension_claim.mutants.md): the
// exemption made a return at the top of extensionClaimRefusalUnder, so it covers rule 2 too, and the grandfathered
// row goes red.
func TestAGrandfatheredFileKeepsRule2(t *testing.T) {
	t.Parallel()
	source := "import { join } from \"node:path\";\nimport { legacy } from \"./legacy\";\nexport const joined: string = join(legacy, 'b');\n"
	modules := map[string]string{"main.a": source, "legacy.ts": "export const legacy: string = 'legacy';\n"}
	for _, row := range []struct {
		name          string
		grandfathered map[string]bool
		where         string
		fix           string
	}{
		{"grandfathered", map[string]bool{claimTextHash(source): true}, "main.a:2:24", "every relative import must carry its file's extension: write \"./legacy.ts\""},
		{"not grandfathered", map[string]bool{}, "main.a:1:22", hostImportFix},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := extensionClaimUnder(t, "main.a", modules, row.grandfathered)
			var refused *Refused
			if !errors.As(err, &refused) || filepath.Base(refused.Where) != row.where || refused.Fix != row.fix {
				t.Fatalf("got %v, want %s refused with %s", err, row.where, row.fix)
			}
		})
	}
}

// A package is judged by the file its name resolves to, never by its name: one whose module is a .d.ts is a claim
// nobody proved, and the .ts words, a package named adamic-impostor among them. Mutants
// (extension_claim.mutants.md): moduleClaimBreak keeping what no trusted file declares, and both rows go red;
// moduleClaimBreak admitting a name that starts with adamic, and the impostor row goes red.
func TestAPackageIsJudgedByTheFileItResolvesTo(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"declared-package", "adamic-impostor"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := lowerTree(t, "main.a", map[string]string{
				"main.a":                                 "import { value } from \"" + name + "\";\nconsole.log(value.toFixed(1));\n",
				"node_modules/" + name + "/package.json": "{\n\t\"name\": \"" + name + "\",\n\t\"version\": \"1.0.0\",\n\t\"types\": \"./index.d.ts\"\n}\n",
				"node_modules/" + name + "/index.d.ts":   "export declare const value: number;\n",
			})
			var refused *Refused
			if !errors.As(err, &refused) || filepath.Base(refused.Where) != "main.a:1:23" || refused.Fix != typeScriptImportFix {
				t.Fatalf("got %v, want main.a:1:23 refused with %s", err, typeScriptImportFix)
			}
		})
	}
}
