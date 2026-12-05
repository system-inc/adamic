package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// copyClaimOf lowers a copy of a listed file the way stage1/cohere/lint's tests do: an original tree and a copy tree
// are written to two directories, the program is told the second holds copies of the first (load.Program.CopiedFrom),
// and extensionClaimRefusalListed judges the copy's entry alone, under no grandfathered text of its own and the lines
// the test lists. rewritten, when set, is the original's absolute directory the copy's imports are respelled with, as
// rewritePortImports does.
func copyClaimOf(t *testing.T, entry string, original, copied map[string]string, listed func(originalDirectory string) map[string]string, named func(program *load.Program, copyDirectory, originalDirectory string)) error {
	t.Helper()
	originalDirectory, copyDirectory := t.TempDir(), t.TempDir()
	write := func(directory string, files map[string]string) {
		for name, source := range files {
			full := filepath.Join(directory, name)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			resolved := strings.ReplaceAll(strings.ReplaceAll(source, "<original>", filepath.ToSlash(originalDirectory)), "<copy>", filepath.ToSlash(copyDirectory))
			if err := os.WriteFile(full, []byte(resolved), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(originalDirectory, original)
	write(copyDirectory, copied)
	program, err := load.Load([]string{filepath.Join(copyDirectory, entry)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if named != nil {
		named(program, copyDirectory, originalDirectory)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	t.Cleanup(release)
	return (&lowering{program: program, checker: checked}).extensionClaimRefusalListed(program.Files()[0], map[string]bool{}, listed(originalDirectory))
}

// namedDirectory names the whole copy directory a copy of the original directory, as copyPort's copies are.
func namedDirectory(program *load.Program, copyDirectory, originalDirectory string) {
	program.CopiedFrom(copyDirectory, originalDirectory)
}

// The text of a listed original, and the helper the original and its copies import.
const (
	listedRule   = "import { helper } from './helper.ts';\nexport const rule: string = helper() + 'rule';\n"
	listedHelper = "export function helper(): string { return 'helper'; }\n"
)

// listedAs is the lines of a list that holds listedRule at rules/rule.a.
func listedAs(originalDirectory string) map[string]string {
	return map[string]string{"rules/rule.a": claimTextHash(listedRule)}
}

// A copy of a listed file borrows its original's exemption from rule 1 (#w3h2sx6, Adamic's ruling): a mutant, which
// edits a rule's text, and a copy whose imports are respelled as absolute paths, which names the same files. Mutants
// (extension_claim.mutants.md): the list not asked, which rows 'a copy of an unlisted file' and 'a copy of a listed
// file whose text changed' turn red, and the import subset not asked, which 'a copy that adds an import' turns red.
func TestACopyOfAListedFileBorrowsItsExemption(t *testing.T) {
	t.Parallel()
	// moved/rule.a exists in the original directory but is not on the list, so the directory root, which comes first,
	// finds a readable original that lends nothing and must not end the search: the file root after it is the one that
	// names the listed file. A directory root that gave no readable original would pass whether or not the first root
	// decided.
	original := map[string]string{"rules/rule.a": listedRule, "rules/helper.ts": listedHelper, "moved/rule.a": "export const unlisted: number = 1;\n"}
	mutated := strings.Replace(listedRule, "'rule'", "'mutant'", 1)
	for _, row := range []struct {
		name   string
		entry  string
		copied map[string]string
		named  func(*load.Program, string, string)
	}{
		{"a mutant", "rules/rule.a", map[string]string{"rules/rule.a": mutated, "rules/helper.ts": listedHelper}, namedDirectory},
		{"imports respelled as absolute paths", "rules/rule.a", map[string]string{"rules/rule.a": strings.Replace(listedRule, "'./helper.ts'", "'<original>/rules/helper.ts'", 1), "rules/helper.ts": listedHelper}, namedDirectory},
		// A fixture a package keeps in one place and a harness writes in another, as stage1/cohere/lint writes
		// testdata/serialization/rule.a into a port's rules, names the one file as the copy of the other.
		// The copy sits in moved/ and imports the helper by the path that reaches rules/helper.ts from there, the file the
		// original's own ./helper.ts names: both resolve to the copy tree's rules/helper.ts and the original tree's.
		{"a mutant at another path, named as one file", "moved/rule.a", map[string]string{"moved/rule.a": strings.Replace(mutated, "'./helper.ts'", "'../rules/helper.ts'", 1), "rules/helper.ts": listedHelper}, func(program *load.Program, copyDirectory, originalDirectory string) {
			// The directory is named too, as lowerPort names it, and gives moved/rule.a an original that is unlisted;
			// the file's own root is then the one that lends it its exemption.
			program.CopiedFrom(copyDirectory, originalDirectory)
			program.CopiedFrom(filepath.Join(copyDirectory, "moved/rule.a"), filepath.Join(originalDirectory, "rules/rule.a"))
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if err := copyClaimOf(t, row.entry, original, row.copied, listedAs, row.named); err != nil {
				t.Fatalf("a copy of a listed file with its original's imports was refused: %v", err)
			}
		})
	}
}

// A copy borrows nothing it hasn't earned. Each row is refused as the `.a` it is, with the words of the import it
// breaks the claim by. Mutants (extension_claim.mutants.md): the list not asked, which 'a copy of an unlisted file' and
// 'a copy of a listed file whose text changed' turn red; the import subset not asked, which 'a copy that adds an
// import' turns red; and the imports compared by base name, which 'a copy that imports another file with its
// original's base name' and 'a copy that imports an absolute path elsewhere in its own tree' turn red.
func TestACopyThatEarnsNoExemptionIsRefused(t *testing.T) {
	t.Parallel()
	original := map[string]string{"rules/rule.a": listedRule, "rules/helper.ts": listedHelper}
	mutant := map[string]string{"rules/rule.a": strings.Replace(listedRule, "'rule'", "'mutant'", 1), "rules/helper.ts": listedHelper}
	addsAnImport := map[string]string{
		"rules/rule.a":    "import { helper } from './helper.ts';\nimport { other } from './other.ts';\nexport const rule: string = helper() + other();\n",
		"rules/helper.ts": listedHelper,
		"rules/other.ts":  "export function other(): string { return 'other'; }\n",
	}
	// A different file with the base name of one the original imports. Resolved to its path it is not the original's
	// helper, and compared by base name it would be.
	sameBaseName := map[string]string{
		"rules/rule.a":        "import { helper } from './sub/helper.ts';\nexport const rule: string = helper() + 'rule';\n",
		"rules/helper.ts":     listedHelper,
		"rules/sub/helper.ts": listedHelper,
	}
	// An absolute path into the copy's own tree, which carried onto the original's names a file the original lacks.
	absoluteElsewhere := map[string]string{
		"rules/rule.a":        "import { helper } from '<copy>/elsewhere/helper.ts';\nexport const rule: string = helper() + 'rule';\n",
		"rules/helper.ts":     listedHelper,
		"elsewhere/helper.ts": listedHelper,
	}
	for _, row := range []struct {
		name   string
		copied map[string]string
		listed func(string) map[string]string
		named  func(*load.Program, string, string)
	}{
		{"a copy that adds an import", addsAnImport, listedAs, namedDirectory},
		{"a copy that imports another file with its original's base name", sameBaseName, listedAs, namedDirectory},
		{"a copy that imports an absolute path elsewhere in its own tree", absoluteElsewhere, listedAs, namedDirectory},
		{"a copy of an unlisted file", mutant, func(string) map[string]string { return map[string]string{} }, namedDirectory},
		{"a copy of a listed file whose text changed", mutant, func(string) map[string]string {
			return map[string]string{"rules/rule.a": claimTextHash(listedRule + "// edited since it was listed\n")}
		}, namedDirectory},
		{"a file under no root a test named", mutant, listedAs, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := copyClaimOf(t, "rules/rule.a", original, row.copied, row.listed, row.named)
			if err == nil || !strings.Contains(err.Error(), typeScriptImportFix) {
				t.Fatalf("want the claim's refusal of the .ts import, got %v", err)
			}
		})
	}
}

// A copy is lent rule 1 alone: an original that is listed and writes an import with no extension, which rule 2 refuses in
// every file, lends its copy nothing against rule 2.
func TestACopyOfAListedFileStillKeepsRule2(t *testing.T) {
	t.Parallel()
	extensionless := "import { helper } from './helper';\nexport const rule: string = helper();\n"
	original := map[string]string{"rules/rule.a": extensionless, "rules/helper.ts": listedHelper}
	copied := map[string]string{"rules/rule.a": extensionless + "// a mutant\n", "rules/helper.ts": listedHelper}
	err := copyClaimOf(t, "rules/rule.a", original, copied, func(string) map[string]string {
		return map[string]string{"rules/rule.a": claimTextHash(extensionless)}
	}, namedDirectory)
	if err == nil || !strings.Contains(err.Error(), "names no extension") {
		t.Fatalf("want rule 2's refusal of the extensionless import, got %v", err)
	}
}
