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
func copyClaimOf(t *testing.T, entry string, original, copied map[string]string, listed func(originalDirectory string) map[string]string, named bool) error {
	t.Helper()
	originalDirectory, copyDirectory := t.TempDir(), t.TempDir()
	write := func(directory string, files map[string]string) {
		for name, source := range files {
			full := filepath.Join(directory, name)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(strings.ReplaceAll(source, "<original>", filepath.ToSlash(originalDirectory))), 0o644); err != nil {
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
	if named {
		program.CopiedFrom(copyDirectory, originalDirectory)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	t.Cleanup(release)
	return (&lowering{program: program, checker: checked}).extensionClaimRefusalListed(program.Files()[0], map[string]bool{}, listed(originalDirectory))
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
	original := map[string]string{"rules/rule.a": listedRule, "rules/helper.ts": listedHelper}
	for _, row := range []struct {
		name   string
		copied map[string]string
	}{
		{"a mutant", map[string]string{"rules/rule.a": strings.Replace(listedRule, "'rule'", "'mutant'", 1), "rules/helper.ts": listedHelper}},
		{"imports respelled as absolute paths", map[string]string{"rules/rule.a": strings.Replace(listedRule, "'./helper.ts'", "'<original>/rules/helper.ts'", 1), "rules/helper.ts": listedHelper}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if err := copyClaimOf(t, "rules/rule.a", original, row.copied, listedAs, true); err != nil {
				t.Fatalf("a copy of a listed file with its original's imports was refused: %v", err)
			}
		})
	}
}

// A copy borrows nothing it hasn't earned. Each row is refused as the `.a` it is, with the words of the import it
// breaks the claim by.
func TestACopyThatEarnsNoExemptionIsRefused(t *testing.T) {
	t.Parallel()
	original := map[string]string{"rules/rule.a": listedRule, "rules/helper.ts": listedHelper}
	mutant := map[string]string{"rules/rule.a": strings.Replace(listedRule, "'rule'", "'mutant'", 1), "rules/helper.ts": listedHelper}
	addsAnImport := map[string]string{
		"rules/rule.a":   "import { helper } from './helper.ts';\nimport { other } from './other.ts';\nexport const rule: string = helper() + other();\n",
		"rules/helper.ts": listedHelper,
		"rules/other.ts":  "export function other(): string { return 'other'; }\n",
	}
	for _, row := range []struct {
		name   string
		copied map[string]string
		listed func(string) map[string]string
		named  bool
	}{
		{"a copy that adds an import", addsAnImport, listedAs, true},
		{"a copy of an unlisted file", mutant, func(string) map[string]string { return map[string]string{} }, true},
		{"a copy of a listed file whose text changed", mutant, func(string) map[string]string {
			return map[string]string{"rules/rule.a": claimTextHash(listedRule + "// edited since it was listed\n")}
		}, true},
		{"a file under no root a test named", mutant, listedAs, false},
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
	}, true)
	if err == nil || !strings.Contains(err.Error(), "names no extension") {
		t.Fatalf("want rule 2's refusal of the extensionless import, got %v", err)
	}
}
