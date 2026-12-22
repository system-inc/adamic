package cohere_settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The records input fixtures are stock tsc's inputs, not adamic's programs:
// go/tests/typescript/fixtures/records/probe-inputs.py copies each case's directory, renames its .a files to .ts and
// runs TypeScript 6.0.3's tsc on the copy. Each case's tsconfig.json names a main.ts only that copy holds, so to cohere
// the directories are projects that check nothing, and Cohere.ts ignores them as input (#2r34c86). This test holds
// the ignore to its claim: no case's tsconfig names a file its directory holds, which would make it a program whose
// findings the ignore hides, and the directories are the cases the probe's manifest runs.

// recordsInputFixtures is the directory of the probe's cases, and recordsInputPattern the ignore entry naming it.
const (
	recordsInputFixtures = "go/tests/typescript/fixtures/records/input-fixtures"
	recordsInputPattern  = recordsInputFixtures + "/**"
)

// recordsInputProbe is the script the ignore entry's reason names as the one reader of these inputs.
const recordsInputProbe = "probe-inputs.py"

// checkRecordsInputFixtures holds the records input fixtures under root to Cohere.ts's ignore of them, given as
// settings: the entry is there, of kind Input, and its reason names the probe; every directory is a case the manifest
// names and every case the manifest names is a directory; and each case's tsconfig.json names its program by a files
// list alone, none of which is in the directory, so no case is a program cohere would compile.
func checkRecordsInputFixtures(root string, settings []byte) []string {
	problems := []string{}
	entries, entriesError := ignoreEntriesOf(settings, rootSettingsFile)
	if entriesError != nil {
		problems = append(problems, fmt.Sprintf("%s's ignorePatterns don't parse: %v", rootSettingsFile, entriesError))
	}
	found := false
	for _, entry := range entries {
		if entry.Pattern != recordsInputPattern {
			continue
		}
		found = true
		if entry.Kind != "Input" {
			problems = append(problems, fmt.Sprintf("%s is ignored as kind %q, where stock tsc's inputs are kind "+
				"\"Input\"", recordsInputPattern, entry.Kind))
		}
		if !strings.Contains(entry.Reason, recordsInputProbe) {
			problems = append(problems, fmt.Sprintf("%s: its reason no longer names %s, the probe that reads these "+
				"inputs", recordsInputPattern, recordsInputProbe))
		}
	}
	if !found {
		problems = append(problems, fmt.Sprintf("%s has no ignorePatterns entry for %s, so each case's "+
			"tsconfig.json reads as a project cohere didn't check", rootSettingsFile, recordsInputPattern))
	}

	manifestPath := recordsInputFixtures + "/manifest.json"
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(manifestPath)))
	if readError != nil {
		return append(problems, fmt.Sprintf("%s can't be read: %v", manifestPath, readError))
	}
	var manifest []struct {
		Name string `json:"name"`
	}
	if unmarshalError := json.Unmarshal(contents, &manifest); unmarshalError != nil {
		return append(problems, fmt.Sprintf("%s doesn't parse: %v", manifestPath, unmarshalError))
	}
	named := map[string]bool{}
	for _, entry := range manifest {
		named[entry.Name] = true
	}

	directoryEntries, readDirectoryError := os.ReadDir(filepath.Join(root, filepath.FromSlash(recordsInputFixtures)))
	if readDirectoryError != nil {
		return append(problems, fmt.Sprintf("%s can't be read: %v", recordsInputFixtures, readDirectoryError))
	}
	present := map[string]bool{}
	for _, directoryEntry := range directoryEntries {
		if !directoryEntry.IsDir() {
			continue
		}
		present[directoryEntry.Name()] = true
		if !named[directoryEntry.Name()] {
			problems = append(problems, fmt.Sprintf("%s/%s isn't named in manifest.json, so probe-inputs.py never "+
				"runs it", recordsInputFixtures, directoryEntry.Name()))
		}
		problems = append(problems, recordsInputTsconfigProblems(root, directoryEntry.Name())...)
	}
	if len(present) == 0 {
		problems = append(problems, fmt.Sprintf("no case directory was read under %s", recordsInputFixtures))
	}
	missing := []string{}
	for name := range named {
		if !present[name] {
			missing = append(missing, fmt.Sprintf("manifest.json names %s, which isn't a directory under %s", name,
				recordsInputFixtures))
		}
	}
	sort.Strings(missing)
	return append(problems, missing...)
}

// recordsInputTsconfigProblems reports a case's tsconfig.json that would make the case a program: one that names its
// files by include or by default rather than by a files list, or whose files list names a file the directory holds.
// A case without a tsconfig.json is no project, so it has nothing to report.
func recordsInputTsconfigProblems(root, name string) []string {
	tsconfigPath := recordsInputFixtures + "/" + name + "/tsconfig.json"
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(tsconfigPath)))
	if os.IsNotExist(readError) {
		return nil
	}
	if readError != nil {
		return []string{fmt.Sprintf("%s can't be read: %v", tsconfigPath, readError)}
	}
	cleaned := jsoncTrailingComma.ReplaceAll(jsoncComment.ReplaceAll(contents, nil), []byte("$1"))
	var tsconfig struct {
		Files   []string        `json:"files"`
		Include json.RawMessage `json:"include"`
	}
	if unmarshalError := json.Unmarshal(cleaned, &tsconfig); unmarshalError != nil {
		return []string{fmt.Sprintf("%s doesn't parse: %v", tsconfigPath, unmarshalError)}
	}
	if tsconfig.Include != nil || len(tsconfig.Files) == 0 {
		return []string{fmt.Sprintf("%s names its program by include or by default rather than by a files list, so "+
			"cohere could compile a file it holds", tsconfigPath)}
	}
	problems := []string{}
	for _, file := range tsconfig.Files {
		filePath := filepath.Join(root, filepath.FromSlash(recordsInputFixtures), name, filepath.FromSlash(file))
		if _, statError := os.Stat(filePath); statError == nil {
			problems = append(problems, fmt.Sprintf("%s names %s, which is in the directory: the case is a program "+
				"cohere compiles, and the ignore of %s would hide its findings", tsconfigPath, file,
				recordsInputPattern))
		}
	}
	return problems
}

func TestRecordsInputFixturesAreOnlyTheProbesInputs(test *testing.T) {
	test.Parallel()
	// The check reads the manifest and each case's tsconfig.json, and which paths the cases hold.
	// Reads: go/tests/typescript/fixtures/records/input-fixtures/manifest.json
	// Reads: go/tests/typescript/fixtures/records/input-fixtures/*/tsconfig.json
	// Reads paths: go/tests/typescript/fixtures/records/input-fixtures/*
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// Reads: Cohere.ts
	settings, readError := os.ReadFile(filepath.Join(root, rootSettingsFile))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, problem := range checkRecordsInputFixtures(root, settings) {
		test.Error(problem)
	}
}

// TestRecordsInputFixturesCheckCanFail plants each way the ignore of the records inputs goes wrong in a tree of its
// own, beside a sound one, and requires the check to report it: a case whose tsconfig names a file it holds or names
// its files by include, a directory the manifest doesn't name, a case the manifest names that isn't there, and the
// ignore entry gone or no longer naming the probe.
func TestRecordsInputFixturesCheckCanFail(test *testing.T) {
	test.Parallel()
	entry := func(reason string) string {
		return fmt.Sprintf(`{pattern: %q, reason: %q, kind: 'Input'},`, recordsInputPattern, reason)
	}
	settings := func(entries ...string) []byte {
		return cohereTypeScript("{\n    // a comment, as Cohere.ts may hold\n    ignorePatterns: [\n" +
			"        'review/**',\n        " + strings.Join(entries, "\n        ") + "\n    ],\n}")
	}
	soundSettings := settings(entry("Stock tsc's inputs, which probe-inputs.py renames to .ts and runs."))
	soundManifest := `[{"name": "01_case"}, {"name": "02_case"}]`
	soundTsconfig := `{"compilerOptions": {"noEmit": true}, "files": ["main.ts"]}`
	soundFiles := map[string]string{
		recordsInputFixtures + "/manifest.json":         soundManifest,
		recordsInputFixtures + "/01_case/main.a":        "export {};\n",
		recordsInputFixtures + "/01_case/tsconfig.json": soundTsconfig,
		recordsInputFixtures + "/02_case/main.a":        "export {};\n",
		recordsInputFixtures + "/02_case/tsconfig.json": soundTsconfig,
	}
	for _, row := range []struct {
		name string
		// files replaces the sound tree's files by path, an empty one removed; rootSettings replaces Cohere.ts.
		files        map[string]string
		rootSettings []byte
		want         string
	}{
		{name: "sound"},
		{
			name:  "a named file is in the directory",
			files: map[string]string{recordsInputFixtures + "/01_case/main.ts": "export {};\n"},
			want:  recordsInputFixtures + "/01_case/tsconfig.json names main.ts, which is in the directory",
		},
		{
			name: "files named by include",
			files: map[string]string{
				recordsInputFixtures + "/02_case/tsconfig.json": `{"include": ["*.ts"]}`,
			},
			want: recordsInputFixtures + "/02_case/tsconfig.json names its program by include or by default",
		},
		{
			name:  "a directory the manifest doesn't name",
			files: map[string]string{recordsInputFixtures + "/03_case/tsconfig.json": soundTsconfig},
			want:  recordsInputFixtures + "/03_case isn't named in manifest.json",
		},
		{
			name: "a case the manifest names isn't there",
			files: map[string]string{
				recordsInputFixtures + "/02_case/main.a":        "",
				recordsInputFixtures + "/02_case/tsconfig.json": "",
			},
			want: "manifest.json names 02_case, which isn't a directory under " + recordsInputFixtures,
		},
		{
			name:         "entry gone",
			rootSettings: settings(),
			want:         rootSettingsFile + " has no ignorePatterns entry for " + recordsInputPattern,
		},
		{
			name:         "reason no longer names the probe",
			rootSettings: settings(entry("Stock tsc's inputs, run by a script.")),
			want:         recordsInputPattern + ": its reason no longer names probe-inputs.py",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			root := test.TempDir()
			plantedFiles := map[string]string{}
			for name, content := range soundFiles {
				plantedFiles[name] = content
			}
			for name, content := range row.files {
				plantedFiles[name] = content
			}
			for name, content := range plantedFiles {
				if content == "" {
					continue
				}
				filePath := filepath.Join(root, filepath.FromSlash(name))
				if mkdirError := os.MkdirAll(filepath.Dir(filePath), 0o755); mkdirError != nil {
					test.Fatal(mkdirError)
				}
				if writeError := os.WriteFile(filePath, []byte(content), 0o600); writeError != nil {
					test.Fatal(writeError)
				}
			}
			rootSettings := soundSettings
			if row.rootSettings != nil {
				rootSettings = row.rootSettings
			}
			problems := checkRecordsInputFixtures(root, rootSettings)
			if row.want == "" {
				if len(problems) > 0 {
					test.Fatalf("the sound tree was reported:\n%s", strings.Join(problems, "\n"))
				}
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0], row.want) {
				test.Fatalf("want one problem holding %q, got:\n%s", row.want, strings.Join(problems, "\n"))
			}
		})
	}
}
