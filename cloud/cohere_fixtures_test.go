package cloud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// compilerFixtureDirectories are the directories Cohere.jsonc's compiler fixtures override covers, each named whole:
// the programs the oracle, lower and load tests compile and hold to Node or to a refusal. A directory joins the
// override only by being named here too, so the fence widens by a reviewed edit and never by a glob.
var compilerFixtureDirectories = []string{
	"internal/load/testdata",
	"internal/lower/testdata",
	"internal/oracle/testdata",
}

// compilerFixturesReason is the sentence Kirk's ruling gives for the override (Dec 3, #h2c34ad), held verbatim, and
// compilerFixturesChoice says why the override was chosen over a comment on each line.
const (
	compilerFixturesReason = "these files exist so the compiler meets one construct each, and style rewrites " +
		"would quietly stop the test covering it."
	compilerFixturesChoice = "Kirk chose this over a comment on each line, because a thousand ignore lines would " +
		"move the line numbers and bytes those tests pin"
)

// nodeNamespaceRule is the one rule off on the compiler fixtures that isn't style by cohere's metadata: its category
// is import. It's off by purpose, in a block of its own whose reason says nodeNamespaceReason (Adamic's ruling, Dec 3,
// #h2c34ad), so the style block stays held to style alone.
const (
	nodeNamespaceRule   = "nexus/import-require-node-namespace"
	nodeNamespaceReason = "how a program names a Node module is a construct the lowering meets"
)

// styleRuleTypes are the ported rules the override may turn off, each with the meta.type its upstream gives it, read
// from the versions cohere ports (internal/typescript_language/option_schema/schemas.json's generatedFrom at cohere
// aba50ec7a): eslint 10.8.1's lib/rules for a core rule, @typescript-eslint/eslint-plugin 8.71.0's dist/rules for a
// typescript-eslint one. cohere records no meta.type of its own, so the upstream's is the metadata. Only suggestion and
// layout are style; a rule joins the override with its upstream type written here, and one typed problem is refused.
var styleRuleTypes = map[string]string{
	"arrow-body-style":               "suggestion",
	"logical-assignment-operators":   "suggestion",
	"no-else-return":                 "suggestion",
	"no-empty":                       "suggestion",
	"no-empty-function":              "suggestion",
	"no-extra-boolean-cast":          "suggestion",
	"no-extra-label":                 "suggestion",
	"no-implicit-coercion":           "suggestion",
	"no-lonely-if":                   "suggestion",
	"no-multi-assign":                "suggestion",
	"no-param-reassign":              "suggestion",
	"no-undef-init":                  "suggestion",
	"no-unneeded-ternary":            "suggestion",
	"no-unused-labels":               "suggestion",
	"no-useless-call":                "suggestion",
	"no-useless-computed-key":        "suggestion",
	"no-useless-return":              "suggestion",
	"object-shorthand":               "suggestion",
	"operator-assignment":            "suggestion",
	"prefer-const":                   "suggestion",
	"prefer-exponentiation-operator": "suggestion",
	"prefer-object-has-own":          "suggestion",
	"prefer-object-spread":           "suggestion",
	"prefer-rest-params":             "suggestion",
	"prefer-template":                "suggestion",
	"yoda":                           "suggestion",

	"@typescript-eslint/array-type":                             "suggestion",
	"@typescript-eslint/consistent-generic-constructors":        "suggestion",
	"@typescript-eslint/consistent-indexed-object-style":        "suggestion",
	"@typescript-eslint/consistent-type-assertions":             "suggestion",
	"@typescript-eslint/consistent-type-imports":                "suggestion",
	"@typescript-eslint/dot-notation":                           "suggestion",
	"@typescript-eslint/method-signature-style":                 "suggestion",
	"@typescript-eslint/no-base-to-string":                      "suggestion",
	"@typescript-eslint/no-duplicate-type-constituents":         "suggestion",
	"@typescript-eslint/no-empty-object-type":                   "suggestion",
	"@typescript-eslint/no-explicit-any":                        "suggestion",
	"@typescript-eslint/no-inferrable-types":                    "suggestion",
	"@typescript-eslint/no-meaningless-void-operator":           "suggestion",
	"@typescript-eslint/no-shadow":                              "suggestion",
	"@typescript-eslint/no-unnecessary-boolean-literal-compare": "suggestion",
	"@typescript-eslint/no-unnecessary-qualifier":               "suggestion",
	"@typescript-eslint/no-unnecessary-template-expression":     "suggestion",
	"@typescript-eslint/no-unused-expressions":                  "suggestion",
	"@typescript-eslint/no-useless-default-assignment":          "suggestion",
	"@typescript-eslint/prefer-for-of":                          "suggestion",
	"@typescript-eslint/prefer-includes":                        "suggestion",
	"@typescript-eslint/prefer-nullish-coalescing":              "suggestion",
	"@typescript-eslint/prefer-regexp-exec":                     "suggestion",
	"@typescript-eslint/prefer-return-this-type":                "suggestion",
}

// houseStyleRule is a house rule in the consistency category of cohere's naming scheme (policy/RuleNaming.json:
// "One house spelling for names, comments, folders and syntax, where two forms would work"), the house's style.
// adamic's rules are named outside the scheme and are never style.
var houseStyleRule = regexp.MustCompile(`^(nexus|structure|base)/consistency-[a-z-]+$`)

// cohereOverride is one entry of Cohere.jsonc's overrides, in the shape cohere's settings loader reads (rawOverride).
type cohereOverride struct {
	Files  []string                   `json:"files"`
	Rules  map[string]json.RawMessage `json:"rules"`
	Reason string                     `json:"reason"`
}

// checkCompilerFixturesOverride holds Cohere.jsonc's compiler fixtures overrides to their fence. One block gives the
// ruling's reason, and every rule it names is off and is a style rule by cohere's metadata. One more gives
// nodeNamespaceReason and turns off nodeNamespaceRule alone. Each one's files are exactly compilerFixtureDirectories,
// each written as the whole directory, and no file outside them falls under either.
func checkCompilerFixturesOverride(root string, settings []byte) []string {
	cleaned := jsoncTrailingComma.ReplaceAll(jsoncComment.ReplaceAll(settings, nil), []byte("$1"))
	var document struct {
		Overrides []cohereOverride `json:"overrides"`
	}
	if unmarshalError := json.Unmarshal(cleaned, &document); unmarshalError != nil {
		return []string{fmt.Sprintf("Cohere.jsonc doesn't parse: %v", unmarshalError)}
	}
	problems := []string{}
	style, missing := overrideGiving(document.Overrides, compilerFixturesReason, "the compiler fixtures' reason")
	if missing != "" {
		problems = append(problems, missing)
	} else {
		if !strings.Contains(style.Reason, compilerFixturesChoice) {
			problems = append(problems, "the compiler fixtures override's reason doesn't say why it was chosen over a "+
				"comment on each line")
		}
		problems = append(problems, fixtureFilesProblems(root, style.Files)...)
		problems = append(problems, fixtureRulesProblems(style.Rules)...)
	}
	purpose, missing := overrideGiving(document.Overrides, nodeNamespaceReason, "the Node namespace reason")
	if missing != "" {
		return append(problems, missing)
	}
	problems = append(problems, fixtureFilesProblems(root, purpose.Files)...)
	for name, setting := range purpose.Rules {
		if name != nodeNamespaceRule || !bytes.Equal(bytes.TrimSpace(setting), []byte(`"off"`)) {
			problems = append(problems, fmt.Sprintf("the Node namespace override sets %s to %s, where it turns off "+
				"%s alone", name, setting, nodeNamespaceRule))
		}
	}
	if _, named := purpose.Rules[nodeNamespaceRule]; !named {
		problems = append(problems, fmt.Sprintf("the Node namespace override doesn't name %s", nodeNamespaceRule))
	}
	return problems
}

// overrideGiving returns the one override whose reason contains reason, or a problem naming how many do when that
// isn't one.
func overrideGiving(overrides []cohereOverride, reason, described string) (cohereOverride, string) {
	var giving []cohereOverride
	for _, override := range overrides {
		if strings.Contains(override.Reason, reason) {
			giving = append(giving, override)
		}
	}
	if len(giving) != 1 {
		return cohereOverride{}, fmt.Sprintf("%d overrides give %s, where one should", len(giving), described)
	}
	return giving[0], ""
}

// fixtureFilesProblems reports a files list that isn't exactly compilerFixtureDirectories, each as "<directory>/**",
// a listed directory that isn't in the tree, and any file in the tree a pattern matches outside the listed
// directories. The walk skips .git, node_modules and the cohere submodule, which ignorePatterns keeps out of every run.
func fixtureFilesProblems(root string, files []string) []string {
	problems := []string{}
	listed := map[string]bool{}
	for _, directory := range compilerFixtureDirectories {
		listed[directory] = true
	}
	named := map[string]bool{}
	for _, pattern := range files {
		directory, isWhole := strings.CutSuffix(pattern, "/**")
		if !isWhole || strings.ContainsAny(directory, "*?{[") || !listed[directory] {
			problems = append(problems, fmt.Sprintf("%s isn't a directory compilerFixtureDirectories lists, "+
				"written as <directory>/**", pattern))
			continue
		}
		named[directory] = true
	}
	for _, directory := range compilerFixtureDirectories {
		if !named[directory] {
			problems = append(problems, fmt.Sprintf("%s is listed but the override doesn't name it", directory))
		}
		information, statError := os.Stat(filepath.Join(root, filepath.FromSlash(directory)))
		if statError != nil || !information.IsDir() {
			problems = append(problems, fmt.Sprintf("%s is listed but isn't a directory in the tree", directory))
		}
	}
	walkError := filepath.WalkDir(root, func(walked string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, walked)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if relative == ".git" || relative == "cohere" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		for _, directory := range compilerFixtureDirectories {
			if strings.HasPrefix(relative, directory+"/") {
				return nil
			}
		}
		for _, pattern := range files {
			if globMatches(pattern, relative) {
				problems = append(problems, fmt.Sprintf("%s falls under the compiler fixtures override (%s) "+
					"outside its directories", relative, pattern))
				break
			}
		}
		return nil
	})
	if walkError != nil {
		problems = append(problems, fmt.Sprintf("walking the tree: %v", walkError))
	}
	return problems
}

// fixtureRulesProblems reports a rule the override sets to anything but off, and one cohere's metadata doesn't call
// style: neither a house consistency-* rule nor a ported rule whose upstream meta.type styleRuleTypes records as
// suggestion or layout.
func fixtureRulesProblems(rules map[string]json.RawMessage) []string {
	problems := []string{}
	names := make([]string, 0, len(rules))
	for name := range rules {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !bytes.Equal(bytes.TrimSpace(rules[name]), []byte(`"off"`)) {
			problems = append(problems, fmt.Sprintf("%s is set to %s, where the override only turns rules off",
				name, rules[name]))
		}
		metaType := styleRuleTypes[name]
		if houseStyleRule.MatchString(name) || metaType == "suggestion" || metaType == "layout" {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s isn't a style rule by cohere's metadata, so the compiler "+
			"fixtures override can't turn it off", name))
	}
	if len(names) == 0 {
		problems = append(problems, "the compiler fixtures override names no rule")
	}
	return problems
}

// globMatches reports whether a slash-separated path matches pattern as cohere matches one: `**` is any number of
// whole segments, including none, `{a,b}` is alternation, and `*` and `?` stay within a segment.
func globMatches(pattern, relative string) bool {
	if open := strings.Index(pattern, "{"); open >= 0 {
		if closing := strings.Index(pattern[open:], "}"); closing > 0 {
			for alternative := range strings.SplitSeq(pattern[open+1:open+closing], ",") {
				if globMatches(pattern[:open]+alternative+pattern[open+closing+1:], relative) {
					return true
				}
			}
			return false
		}
	}
	return segmentsMatch(strings.Split(pattern, "/"), strings.Split(relative, "/"))
}

// segmentsMatch matches pattern's segments against a path's, one segment at a time.
func segmentsMatch(pattern, segments []string) bool {
	if len(pattern) == 0 {
		return len(segments) == 0
	}
	if pattern[0] == "**" {
		for skipped := range len(segments) + 1 {
			if segmentsMatch(pattern[1:], segments[skipped:]) {
				return true
			}
		}
		return false
	}
	if len(segments) == 0 {
		return false
	}
	matched, matchError := path.Match(pattern[0], segments[0])
	return matchError == nil && matched && segmentsMatch(pattern[1:], segments[1:])
}

func TestCohereCompilerFixturesOverrideIsFenced(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	settings, readError := os.ReadFile(filepath.Join(root, "Cohere.jsonc"))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, problem := range checkCompilerFixturesOverride(root, settings) {
		test.Error(problem)
	}
}

// TestCohereCompilerFixturesOverrideCheckCanFail plants each way the fence breaks, a directory the list doesn't
// name, a wide glob reaching a file outside the list, a listed directory the override drops, a rule set to warn,
// rules that aren't style in the style block, and a second rule in the Node namespace block, and requires each to be
// reported, while the sound entries beside them aren't.
func TestCohereCompilerFixturesOverrideCheckCanFail(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeFile := func(name string) {
		file := filepath.Join(root, filepath.FromSlash(name))
		if mkdirError := os.MkdirAll(filepath.Dir(file), 0o755); mkdirError != nil {
			test.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(file, []byte("console.log(1);\n"), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for _, directory := range compilerFixtureDirectories {
		writeFile(directory + "/program.a")
	}
	writeFile("internal/conformance/testdata/program.a")
	reason, marshalError := json.Marshal(compilerFixturesReason + " " + compilerFixturesChoice + ".")
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	purposeReason, purposeMarshalError := json.Marshal(nodeNamespaceReason + ".")
	if purposeMarshalError != nil {
		test.Fatal(purposeMarshalError)
	}
	settings := `{
    // a comment, as Cohere.jsonc may hold
    "overrides": [
        {
            "files": [
                "internal/oracle/testdata/**",
                "internal/lower/testdata/**",
                "internal/conformance/testdata/**",
                "internal/*/testdata/**",
            ],
            "reason": ` + string(reason) + `,
            "rules": {
                "prefer-template": "off",
                "nexus/consistency-no-enum": "off",
                "no-self-compare": "off",
                "adamic/no-unchecked-cast": "off",
                "nexus/correctness-no-caller-data-mutation": "off",
                "@typescript-eslint/dot-notation": "warn",
                "` + nodeNamespaceRule + `": "off",
            },
        },
        {
            "files": ["internal/load/testdata/**", "internal/lower/testdata/**", "internal/oracle/testdata/**"],
            "reason": ` + string(purposeReason) + `,
            "rules": {"` + nodeNamespaceRule + `": "off", "no-debugger": "off"},
        },
    ],
}`
	problems := strings.Join(checkCompilerFixturesOverride(root, []byte(settings)), "\n")
	for _, want := range []string{
		"internal/conformance/testdata/** isn't a directory compilerFixtureDirectories lists",
		"internal/*/testdata/** isn't a directory compilerFixtureDirectories lists",
		"internal/conformance/testdata/program.a falls under the compiler fixtures override",
		"internal/load/testdata is listed but the override doesn't name it",
		"no-self-compare isn't a style rule",
		"adamic/no-unchecked-cast isn't a style rule",
		"nexus/correctness-no-caller-data-mutation isn't a style rule",
		"@typescript-eslint/dot-notation is set to \"warn\"",
		nodeNamespaceRule + " isn't a style rule",
		"the Node namespace override sets no-debugger to \"off\"",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a broken fence went unreported: want %q in:\n%s", want, problems)
		}
	}
	for _, sound := range []string{"prefer-template", "nexus/consistency-no-enum", "internal/oracle/testdata/**"} {
		if strings.Contains(problems, sound+" ") {
			test.Errorf("a sound entry, %s, was reported:\n%s", sound, problems)
		}
	}
	unreasoned := strings.Replace(settings, compilerFixturesReason, "these files are fixtures.", 1)
	unreasonedProblems := strings.Join(checkCompilerFixturesOverride(root, []byte(unreasoned)), "\n")
	if !strings.Contains(unreasonedProblems, "0 overrides give the compiler fixtures' reason") {
		test.Errorf("an override without the ruling's reason went unreported:\n%s", unreasonedProblems)
	}
}
