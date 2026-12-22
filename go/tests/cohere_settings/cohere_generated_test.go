package cohere_settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/cohere/settings_file_reader"
)

// rootSettingsFile is the root's settings file, which every guard here but the node project's reads. Each guard reads a
// settings file through settings_file_reader, the reader cohere's own loader reads it through, so a guard sees the
// settings cohere sees and keeps no second reader of cohere's format (#9hmtr5n).
const rootSettingsFile = "Cohere.ts"

// cohereIgnoreEntry is one object entry of Cohere.ts's ignorePatterns. A plain string entry carries no kind, and
// an entry naming the check "Types" keeps its files type-checked while they are never linted or formatted.
type cohereIgnoreEntry struct {
	Pattern string `json:"pattern"`
	Reason  string `json:"reason"`
	Kind    string `json:"kind"`
	Check   string `json:"check"`
}

// generatorOfReason reads the generator a generated entry's reason names: "Written by <path>", where the path is a
// file or directory in the tree, optionally followed by 's.
var generatorOfReason = regexp.MustCompile(`^Written by ([A-Za-z0-9_./-]+?)(?:'s)?[ ,]`)

// jsoncComment is a line comment outside a string, and jsoncTrailingComma a comma before a closing bracket, the two
// things a tsconfig.json may hold that encoding/json refuses.
var (
	jsoncComment       = regexp.MustCompile(`(?m)^\s*//.*$`)
	jsoncTrailingComma = regexp.MustCompile(`,(\s*[}\]])`)
)

// checkCohereGeneratedEntries holds every single-file generated entry in settings to its claim: the file is in the
// tree, and the generator its reason names is in the tree and names the file in its own source, so an entry whose
// generator stops writing its file fails here instead of hiding a hand-made file from cohere. A glob entry (npm's
// lockfiles) names a tool outside the tree and is left to its own reason.
func checkCohereGeneratedEntries(root string, settings []byte) []string {
	settingsJson, readError := settings_file_reader.Read(settings, rootSettingsFile)
	if readError != nil {
		return []string{fmt.Sprintf("%s doesn't read: %v", rootSettingsFile, readError)}
	}
	var document struct {
		IgnorePatterns []json.RawMessage `json:"ignorePatterns"`
	}
	if unmarshalError := json.Unmarshal(settingsJson, &document); unmarshalError != nil {
		return []string{fmt.Sprintf("%s doesn't parse: %v", rootSettingsFile, unmarshalError)}
	}
	problems := []string{}
	generated := 0
	for _, raw := range document.IgnorePatterns {
		if bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
			continue
		}
		var entry cohereIgnoreEntry
		if unmarshalError := json.Unmarshal(raw, &entry); unmarshalError != nil {
			problems = append(problems, fmt.Sprintf("an ignore entry doesn't parse: %v", unmarshalError))
			continue
		}
		if entry.Kind != "Generated" || strings.ContainsAny(entry.Pattern, "*?{[") {
			continue
		}
		generated++
		if _, statError := os.Stat(filepath.Join(root, filepath.FromSlash(entry.Pattern))); statError != nil {
			problems = append(problems, fmt.Sprintf("%s is excluded as generated but isn't in the tree", entry.Pattern))
			continue
		}
		match := generatorOfReason.FindStringSubmatch(entry.Reason)
		if match == nil {
			problems = append(
				problems,
				fmt.Sprintf("%s: its reason doesn't open with \"Written by <generator>\"", entry.Pattern),
			)
			continue
		}
		if !generatorNames(filepath.Join(root, filepath.FromSlash(match[1])), filepath.Base(entry.Pattern)) {
			problems = append(
				problems,
				fmt.Sprintf("%s: %s doesn't name it, so nothing shows it still writes it", entry.Pattern, match[1]),
			)
		}
	}
	if generated == 0 {
		problems = append(problems, "no single-file generated entry was read")
	}
	return problems
}

// generatorNames reports whether the generator at generator, a source file or a directory of them (its non-test files),
// spells name in its source.
func generatorNames(generator, name string) bool {
	information, statError := os.Stat(generator)
	if statError != nil {
		return false
	}
	files := []string{generator}
	if information.IsDir() {
		entries, readError := os.ReadDir(generator)
		if readError != nil {
			return false
		}
		files = files[:0]
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasSuffix(entry.Name(), "_test.go") {
				files = append(files, filepath.Join(generator, entry.Name()))
			}
		}
	}
	for _, file := range files {
		source, readError := os.ReadFile(file)
		if readError == nil && bytes.Contains(source, []byte(name)) {
			return true
		}
	}
	return false
}

func TestCohereGeneratedEntriesNameTheirGenerators(test *testing.T) {
	test.Parallel()
	// Each Generated entry of Cohere.ts names a file that must exist and the generator that writes it, whose
	// sources (a file, or a directory's files but its tests) must spell the file's name.
	// Reads paths: go/progress/lane/sanctioned-api.json
	// Reads paths: go/progress/lane/shard-plan.json
	// Reads paths: go/progress/lane/shards.json
	// Reads paths: go/progress/verdict/selection.json
	// Reads paths: go/progress/drivers/tsc/selection.json
	// Reads: go/progress/lane/generate-api.py
	// Reads: go/progress/lane/shard_plan.py
	// Reads: go/progress/verdict/*
	// Reads: go/progress/drivers/tsc/corpus.py
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// Reads: Cohere.ts
	settings, readError := os.ReadFile(filepath.Join(root, rootSettingsFile))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, problem := range checkCohereGeneratedEntries(root, settings) {
		test.Error(problem)
	}
}

// TestCohereGeneratedEntriesCheckCanFail plants the two ways an entry goes stale, a generator that doesn't name the
// file and a file that isn't there, and requires both to be reported.
func TestCohereGeneratedEntriesCheckCanFail(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeFile := func(name, content string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if mkdirError := os.MkdirAll(filepath.Dir(path), 0o755); mkdirError != nil {
			test.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(path, []byte(content), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	writeFile("tools/make.py", "open('out/kept.json', 'w')\n")
	writeFile("out/kept.json", "{}\n")
	writeFile("out/orphan.json", "{}\n")
	settings := cohereTypeScript(`{
    // a comment, as Cohere.ts may hold
    ignorePatterns: [
        'review/**',
        {pattern: 'out/kept.json', reason: 'Written by tools/make.py, which names it.', kind: 'Generated'},
        {pattern: 'out/orphan.json', reason: "Written by tools/make.py, which doesn't name it.", kind: 'Generated'},
        {pattern: 'out/missing.json', reason: "Written by tools/make.py's missing output.", kind: 'Generated'},
    ],
}`)
	problems := strings.Join(checkCohereGeneratedEntries(root, settings), "\n")
	for _, want := range []string{
		"out/orphan.json: tools/make.py doesn't name it",
		"out/missing.json is excluded as generated but isn't in the tree",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a stale entry went unreported: want %q in:\n%s", want, problems)
		}
	}
	if strings.Contains(problems, "out/kept.json") {
		test.Errorf("a sound entry was reported:\n%s", problems)
	}
}

// cohereTypeScript is a planted Cohere.ts whose settings are object, an object literal's text: the one import and the
// one `export default ... satisfies` cohere's reader takes around it.
func cohereTypeScript(object string) []byte {
	return []byte("import type { CohereConfigurationInterface } from '@system-inc/cohere/CohereConfiguration';\n\n" +
		"export default " + object + " satisfies CohereConfigurationInterface;\n")
}
