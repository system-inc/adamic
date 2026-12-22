package cohere_settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/cohere/settings_file_reader"
)

// The format exclusions are the compiler fixtures cohere's format check leaves alone, each named by an ignorePatterns
// entry that keeps its type check, because formatting would undo what makes the file a test (Adamic's ruling, Dec 4,
// #h2c34ad). Everything else takes cohere's format. Two kinds of fixture qualify, each entry opening with its kind's
// sentence: a copy of outside bytes, which formatting would make no longer the copy, and a fixture whose syntax
// shape is its subject, where the formatter would add or remove the very token the test is about. This test holds
// each entry to its claim, so an exclusion outlives neither its file nor the reason it was granted.

// copiedBytesReason and syntaxShapeReason open the reason of every format exclusion, one sentence per kind, verbatim.
const (
	copiedBytesReason = "A copy of outside bytes, held to its origin: formatting would make it no longer the copy."
	syntaxShapeReason = "Syntax shape is the subject: the formatter would add or remove the very token the test is " +
		"about."
)

// nodeProjectSettings is the node project's settings file, which its own run reads alone, so a fixture the node
// project compiles is excluded there, by a pattern relative to its directory.
const nodeProjectSettings = "go/compiler/load/projects/node/Cohere.ts"

// formatExclusion is one fixture an ignore entry keeps out of the format check: the settings file whose entry excludes
// it and its path from the root, then what still holds it there. A copy of outside bytes names its origin's sha256:
// provenance and provenanceKey name the JSON file and the key of its source_hashes that record it, or recordedSha256
// is the hash itself, for a copy whose origin nothing in the tree records. A fixture whose syntax shape is its subject
// names that shape as token, which its text must still match, and says what the token is in holds.
type formatExclusion struct {
	settings string
	path     string

	provenance     string
	provenanceKey  string
	recordedSha256 string

	token *regexp.Regexp
	holds string
}

// literalToken is a token matched as written.
func literalToken(text string) *regexp.Regexp {
	return regexp.MustCompile(regexp.QuoteMeta(text))
}

// formatExclusions are the fixtures Adamic's ruling keeps out of the format check (Dec 4, #h2c34ad): 2 copies of
// outside bytes and 25 fixtures whose syntax shape is the subject.
var formatExclusions = []formatExclusion{
	{
		settings:      rootSettingsFile,
		path:          "go/tests/oracle/testdata/reflect_get/hostErrors.ts",
		provenance:    "go/progress/census/pair/tests/qeanycw/provenance.json",
		provenanceKey: "src/compiler/hostErrors.ts",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/throw_type_error/hostErrors.ts",
		// propertyOf as adaptation 94 (adamic/language/adapt/94-axolotl-property-read) appends it to adaptation 47's
		// src/compiler/hostErrors.ts. No file in the tree records that file's hash, so this is the copy's own sha256 on
		// the day of the ruling, and a change to its bytes has to come with a new origin and a new hash here.
		recordedSha256: "3f87d82aaf99a56d54b4d6e760de66e022ccf20576ca5838de323a37e9e036e0",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/review/agree/fxspptb_4e1649c_raw_crlf.a",
		token:    literalToken("\r"),
		holds:    "a carriage return",
	},
	{
		settings: nodeProjectSettings,
		path:     "go/tests/oracle/testdata/node_source_map/enum_tab_throw.ts",
		token:    regexp.MustCompile(`(?m)^\t[^\n]*new Error\(`),
		holds:    "a tab opening the line of new Error(, the column node_source_map_test.go reads",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/record_parenthesized/p1_value.ts",
		token:    literalToken(`String((r["k"]))`),
		holds:    `the redundant parentheses of String((r["k"]))`,
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/record_parenthesized/p2_optional_length.ts",
		token:    literalToken(`String((r["k"])?.length)`),
		holds:    `the parentheses of (r["k"])?.length`,
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/record_parenthesized/p3_written_template.ts",
		token:    literalToken(`${(r["k"])?.length}`),
		holds:    `the parentheses of (r["k"])?.length`,
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/record_parenthesized/p4_property.ts",
		token:    literalToken(`String((r.k))`),
		holds:    "the redundant parentheses of String((r.k))",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/record_parenthesized/p5_prototype_name.ts",
		token:    literalToken(`String((r["toString"]))`),
		holds:    `the redundant parentheses of String((r["toString"]))`,
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/narrowed_record_optional/stop_try_paren_length.ts",
		token:    literalToken(`String((r["k"])?.length)`),
		holds:    `the parentheses of (r["k"])?.length`,
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/optional_regexp_receiver/121-parenthesized-receiver.ts",
		token:    literalToken("(regex)?.test("),
		holds:    "the parentheses of (regex)?.test",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/cast_slot_hiding/s9_as_parenthesized.a",
		token:    literalToken("f((wide as Node))"),
		holds:    "the redundant parentheses of f((wide as Node))",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/cast_slot_hiding/s9_as_parenthesized.ts",
		token:    literalToken("f((wide as Node))"),
		holds:    "the redundant parentheses of f((wide as Node))",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/tuple_length_write/parenthesized.a",
		token:    literalToken("xs.length = (2)"),
		holds:    "the parentheses of xs.length = (2)",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/tuple_length_write/parenthesized.ts",
		token:    literalToken("xs.length = (2)"),
		holds:    "the parentheses of xs.length = (2)",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/fresh_refused/map_iterator_parenthesized.a",
		token:    literalToken("(map.keys)()"),
		holds:    "the parenthesized callee (map.keys)()",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/047cb0d_n_paren.a",
		token:    literalToken("(count) === undefined"),
		holds:    "the parentheses of (count) === undefined",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/review/agree/fxspptb_047cb0d_n_paren.a",
		token:    literalToken("(count) === undefined"),
		holds:    "the parentheses of (count) === undefined",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/method_presence/class_method.a",
		token:    literalToken("typeof ((counter.step))"),
		holds:    "the redundant parentheses of typeof ((counter.step))",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/generic_function_value_arms.a",
		token:    literalToken("((b ? ((identity)) : ((lower))))"),
		holds:    "the redundant parentheses of ((b ? ((identity)) : ((lower))))",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/node_fs_file_date_now.a",
		token:    regexp.MustCompile(`new Date[^(\w]`),
		holds:    "new Date without an argument list",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/json_decode_coverage_calls.a",
		token:    literalToken("decode<number>((text(value)), /* comment */)"),
		holds:    "the parenthesized argument, trailing comma and comment of decode's call",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/json_decode_scalars.a",
		token:    regexp.MustCompile(`decodeJson<[^>]*>\([^()]*, /\*[^*]*\*/\)`),
		holds:    "a decodeJson call's trailing comma and comment",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/params_namespaces_dotted.a",
		token:    regexp.MustCompile(`namespace [\w.]+ \{\s*;`),
		holds:    "an empty ; statement in a namespace body",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/params_namespaces_types.a",
		token:    regexp.MustCompile(`namespace [\w.]+ \{\s*;`),
		holds:    "an empty ; statement in a namespace body",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/enumeration_literal_keys/string-proto-direct.ts",
		token:    literalToken(`"__proto__":`),
		holds:    "the quoted __proto__ key",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/string_destructuring.a",
		token:    literalToken(`"length":`),
		holds:    "the quoted length key",
	},
	{
		settings: rootSettingsFile,
		path:     "go/tests/oracle/testdata/placeholder_nonnull_alias_reset.a",
		token:    literalToken("class Slot { value: string = undefined!; }"),
		holds:    "the one-line class its negative witness declares on line 1",
	},
}

// ignoreEntriesOf reads the ignorePatterns of settings, the contents of the settings file named settingsFile, its
// object entries only: a plain string entry gives no reason, so it can't be a format exclusion.
func ignoreEntriesOf(settings []byte, settingsFile string) ([]cohereIgnoreEntry, error) {
	settingsJson, readError := settings_file_reader.Read(settings, settingsFile)
	if readError != nil {
		return nil, readError
	}
	var document struct {
		IgnorePatterns []json.RawMessage `json:"ignorePatterns"`
	}
	if unmarshalError := json.Unmarshal(settingsJson, &document); unmarshalError != nil {
		return nil, unmarshalError
	}
	entries := []cohereIgnoreEntry{}
	for _, raw := range document.IgnorePatterns {
		if strings.HasPrefix(strings.TrimSpace(string(raw)), `"`) {
			continue
		}
		var entry cohereIgnoreEntry
		if unmarshalError := json.Unmarshal(raw, &entry); unmarshalError != nil {
			return nil, unmarshalError
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// originSha256 is the sha256 a copy of outside bytes is held to: the one its provenance file records for its origin,
// or the one recorded beside it in formatExclusions.
func originSha256(root string, exclusion formatExclusion) (string, error) {
	if exclusion.provenance == "" {
		return exclusion.recordedSha256, nil
	}
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(exclusion.provenance)))
	if readError != nil {
		return "", readError
	}
	var provenance struct {
		SourceHashes map[string]string `json:"source_hashes"`
	}
	if unmarshalError := json.Unmarshal(contents, &provenance); unmarshalError != nil {
		return "", fmt.Errorf("%s doesn't parse: %w", exclusion.provenance, unmarshalError)
	}
	recorded, found := provenance.SourceHashes[exclusion.provenanceKey]
	if !found {
		return "", fmt.Errorf("%s records no sha256 for %s", exclusion.provenance, exclusion.provenanceKey)
	}
	return recorded, nil
}

// checkFormatExclusions holds the format exclusions the settings files write, keyed by each file's path from root, to
// exclusions both ways. Every exclusion listed is an entry of its settings file, named exactly, opening with its kind's
// sentence, of kind Input and keeping the type check, and its file is in the tree and still what the entry was granted
// for: a copy still has its origin's sha256, and a syntax-shape fixture still holds its token. Every entry that opens
// with either sentence is listed, so an exclusion joins only by a reviewed edit here too.
func checkFormatExclusions(root string, settingsFiles map[string][]byte, exclusions []formatExclusion) []string {
	problems := []string{}
	type excluded struct{ settings, path string }
	written := map[excluded]cohereIgnoreEntry{}
	settingsNames := make([]string, 0, len(settingsFiles))
	for settings := range settingsFiles {
		settingsNames = append(settingsNames, settings)
	}
	sort.Strings(settingsNames)
	for _, settings := range settingsNames {
		entries, entriesError := ignoreEntriesOf(settingsFiles[settings], settings)
		if entriesError != nil {
			problems = append(problems, fmt.Sprintf("%s's ignorePatterns don't parse: %v", settings, entriesError))
			continue
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Reason, copiedBytesReason) &&
				!strings.HasPrefix(entry.Reason, syntaxShapeReason) {
				continue
			}
			if strings.ContainsAny(entry.Pattern, "*?{[") {
				problems = append(problems, fmt.Sprintf("%s excludes %s from formatting by a glob, where each format "+
					"exclusion names one file", settings, entry.Pattern))
				continue
			}
			written[excluded{settings, path.Join(path.Dir(settings), entry.Pattern)}] = entry
		}
	}

	listed := map[excluded]bool{}
	for _, exclusion := range exclusions {
		key := excluded{exclusion.settings, exclusion.path}
		listed[key] = true
		reason := syntaxShapeReason
		if exclusion.token == nil {
			reason = copiedBytesReason
		}
		entry, found := written[key]
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("%s isn't excluded from formatting in %s, as %s with a reason "+
				"opening %q", exclusion.path, exclusion.settings,
				relativeSlashPath(path.Dir(exclusion.settings), exclusion.path), reason))
		case !strings.HasPrefix(entry.Reason, reason):
			problems = append(problems, fmt.Sprintf("%s: its entry in %s doesn't open with %q, its kind's sentence",
				exclusion.path, exclusion.settings, reason))
		case entry.Kind != "Input" || entry.Check != "Types":
			problems = append(problems, fmt.Sprintf("%s: its entry in %s is kind %q with check %q, where a format "+
				"exclusion is kind \"Input\" with check \"Types\", which keeps it type-checked", exclusion.path,
				exclusion.settings, entry.Kind, entry.Check))
		}

		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(exclusion.path)))
		if readError != nil {
			problems = append(problems, fmt.Sprintf("%s is excluded from formatting but isn't in the tree",
				exclusion.path))
			continue
		}
		if exclusion.token != nil {
			if !exclusion.token.Match(source) {
				problems = append(problems, fmt.Sprintf("%s no longer holds %s, the syntax shape its format "+
					"exclusion was granted for", exclusion.path, exclusion.holds))
			}
			continue
		}
		origin, originError := originSha256(root, exclusion)
		if originError != nil {
			problems = append(problems, fmt.Sprintf("%s: reading its origin's sha256: %v", exclusion.path,
				originError))
			continue
		}
		sum := sha256.Sum256(source)
		if actual := hex.EncodeToString(sum[:]); actual != origin {
			problems = append(problems, fmt.Sprintf("%s's sha256 is %s, not its origin's %s: it is no longer the "+
				"copy its format exclusion was granted for", exclusion.path, actual, origin))
		}
	}

	unlisted := []string{}
	for key := range written {
		if !listed[key] {
			unlisted = append(unlisted, fmt.Sprintf("%s excludes %s from formatting, but formatExclusions doesn't "+
				"list it", key.settings, key.path))
		}
	}
	sort.Strings(unlisted)
	return append(problems, unlisted...)
}

func TestFormatExclusionsHoldTheirReasons(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// Reads: Cohere.ts
	// Reads: go/compiler/load/projects/node/Cohere.ts
	// Reads: go/progress/census/pair/tests/qeanycw/provenance.json
	settingsFiles := map[string][]byte{}
	for _, settings := range []string{rootSettingsFile, nodeProjectSettings} {
		contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(settings)))
		if readError != nil {
			test.Fatal(readError)
		}
		settingsFiles[settings] = contents
	}
	for _, problem := range checkFormatExclusions(root, settingsFiles, formatExclusions) {
		test.Error(problem)
	}
}

// TestFormatExclusionsCheckCanFail plants each way a format exclusion goes stale in a tree of its own, beside a sound
// one, and requires the check to report it: a fixture gone, its token formatted away, a copy or its origin changed, an
// entry no list names, one that drops the type check, and one written as a glob.
func TestFormatExclusionsCheckCanFail(test *testing.T) {
	test.Parallel()
	sha256Of := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	entry := func(pattern, reason, check string) string {
		return fmt.Sprintf(`{pattern: %q, reason: %q, kind: 'Input', check: %q},`, pattern, reason, check)
	}
	settings := func(entries ...string) []byte {
		return cohereTypeScript("{\n    // a comment, as Cohere.ts may hold\n    ignorePatterns: [\n" +
			"        'review/**',\n        " + strings.Join(entries, "\n        ") + "\n    ],\n}")
	}
	parenEntry := entry("testdata/paren.a", syntaxShapeReason+" Its parentheses.", "Types")
	copyEntry := entry("testdata/copy.ts", copiedBytesReason+" A copy.", "Types")
	soundSettings := settings(parenEntry, copyEntry)
	nestedSettings := settings(entry("../testdata/origin.ts", copiedBytesReason+" A recorded copy.", "Types"))
	soundFiles := map[string]string{
		"testdata/paren.a":        "f((x));\n",
		"testdata/copy.ts":        "copied\n",
		"testdata/origin.ts":      "origin\n",
		"records/provenance.json": fmt.Sprintf(`{"source_hashes": {"src/origin.ts": %q}}`, sha256Of("origin\n")),
		"testdata/extra.a":        "(x);\n",
	}
	planted := []formatExclusion{
		{settings: rootSettingsFile, path: "testdata/paren.a", token: literalToken("f((x))"), holds: "f((x))"},
		{settings: rootSettingsFile, path: "testdata/copy.ts", recordedSha256: sha256Of("copied\n")},
		{
			settings:      "nested/Cohere.ts",
			path:          "testdata/origin.ts",
			provenance:    "records/provenance.json",
			provenanceKey: "src/origin.ts",
		},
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
			name:  "fixture gone",
			files: map[string]string{"testdata/paren.a": ""},
			want:  "testdata/paren.a is excluded from formatting but isn't in the tree",
		},
		{
			name:  "token formatted away",
			files: map[string]string{"testdata/paren.a": "f(x);\n"},
			want:  "testdata/paren.a no longer holds f((x))",
		},
		{
			name:  "copy changed",
			files: map[string]string{"testdata/copy.ts": "copied;\n"},
			want:  "testdata/copy.ts's sha256 is " + sha256Of("copied;\n"),
		},
		{
			name:  "origin's copy changed",
			files: map[string]string{"testdata/origin.ts": "origin;\n"},
			want:  "testdata/origin.ts's sha256 is " + sha256Of("origin;\n"),
		},
		{
			name: "entry no list names",
			rootSettings: settings(parenEntry, copyEntry,
				entry("testdata/extra.a", syntaxShapeReason+" Unlisted.", "Types")),
			want: "Cohere.ts excludes testdata/extra.a from formatting, but formatExclusions doesn't list it",
		},
		{
			name:         "type check dropped",
			rootSettings: settings(entry("testdata/paren.a", syntaxShapeReason+" Its parentheses.", ""), copyEntry),
			want:         "testdata/paren.a: its entry in Cohere.ts is kind \"Input\" with check \"\"",
		},
		{
			name:         "listed entry missing",
			rootSettings: settings(copyEntry),
			want:         "testdata/paren.a isn't excluded from formatting in Cohere.ts",
		},
		{
			name: "glob",
			rootSettings: settings(parenEntry, copyEntry,
				entry("testdata/*.a", syntaxShapeReason+" Every one.", "Types")),
			want: "Cohere.ts excludes testdata/*.a from formatting by a glob",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			root := test.TempDir()
			for name, content := range soundFiles {
				if replaced, isReplaced := row.files[name]; isReplaced {
					content = replaced
				}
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
			settingsFiles := map[string][]byte{rootSettingsFile: rootSettings, "nested/Cohere.ts": nestedSettings}
			problems := checkFormatExclusions(root, settingsFiles, planted)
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
