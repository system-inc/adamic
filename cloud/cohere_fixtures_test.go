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
	"slices"
	"sort"
	"strings"
	"testing"
)

// compilerFixtureDirectories are the directories the compiler fixtures overrides cover, each named whole: the programs
// the oracle and load tests compile and hold to Node or to a refusal. A directory joins the overrides only by being
// named here too, so the fence widens by a reviewed edit and never by a glob. internal/lower/testdata holds fixtures of
// the same kind, but no tsconfig puts them in a program, so cohere lints none of them, and a pattern naming it would
// reach no file, which cohere refuses as a vacuous selector.
var compilerFixtureDirectories = []string{
	"internal/load/testdata",
	"internal/oracle/testdata",
}

// compilerFixtureProject is a TypeScript project whose program holds compiler fixtures: the settings file its run
// reads, which is its own directory's Cohere.jsonc, and the tsconfig that names its files. cohere checks each project
// discovered under the root in a run of its own, given that project's directory, so a project reads only its own
// directory's Cohere.jsonc, resolves its patterns against that directory, and refuses an override pattern that reaches
// none of its program's files. So every project holding fixtures carries the fence in its own settings file, written
// relative to its own directory, and every fenced directory must hold a file of every such project's program.
type compilerFixtureProject struct {
	settings string
	tsconfig string
}

// compilerFixtureProjects are the projects whose programs hold the compiler fixtures: the root's, and the node
// project's, which names the fixtures that need Node's types, the ones the root tsconfig.json excludes.
var compilerFixtureProjects = []compilerFixtureProject{
	{settings: "Cohere.jsonc", tsconfig: "tsconfig.json"},
	{settings: "internal/load/projects/node/Cohere.jsonc", tsconfig: "internal/load/projects/node/tsconfig.json"},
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
// aba50ec7a and at 67490293): eslint 10.8.1's lib/rules for a core rule, @typescript-eslint/eslint-plugin 8.71.0's
// dist/rules for a typescript-eslint one, @eslint-community/eslint-plugin-eslint-comments 4.8.1's lib/rules for an
// eslint-comments one. cohere records no meta.type of its own, so the upstream's is the metadata. Only suggestion and
// layout are style; a rule joins the override with its upstream type written here, and one typed problem is refused.
var styleRuleTypes = map[string]string{
	"accessor-pairs":                 "suggestion",
	"arrow-body-style":               "suggestion",
	"consistent-this":                "suggestion",
	"default-case-last":              "suggestion",
	"default-param-last":             "suggestion",
	"eqeqeq":                         "suggestion",
	"logical-assignment-operators":   "suggestion",
	"max-classes-per-file":           "suggestion",
	"max-lines":                      "suggestion",
	"no-case-declarations":           "suggestion",
	"no-else-return":                 "suggestion",
	"no-empty":                       "suggestion",
	"no-empty-function":              "suggestion",
	"no-extend-native":               "suggestion",
	"no-extra-boolean-cast":          "suggestion",
	"no-extra-label":                 "suggestion",
	"no-implicit-coercion":           "suggestion",
	"no-lonely-if":                   "suggestion",
	"no-multi-assign":                "suggestion",
	"no-multi-str":                   "suggestion",
	"no-new":                         "suggestion",
	"no-param-reassign":              "suggestion",
	"no-proto":                       "suggestion",
	"no-return-assign":               "suggestion",
	"no-shadow-restricted-names":     "suggestion",
	"no-undef-init":                  "suggestion",
	"no-unneeded-ternary":            "suggestion",
	"no-unused-labels":               "suggestion",
	"no-useless-call":                "suggestion",
	"no-useless-computed-key":        "suggestion",
	"no-useless-concat":              "suggestion",
	"no-useless-escape":              "suggestion",
	"no-useless-return":              "suggestion",
	"no-var":                         "suggestion",
	"object-shorthand":               "suggestion",
	"one-var":                        "suggestion",
	"operator-assignment":            "suggestion",
	"prefer-const":                   "suggestion",
	"prefer-exponentiation-operator": "suggestion",
	"prefer-object-has-own":          "suggestion",
	"prefer-object-spread":           "suggestion",
	"prefer-regex-literals":          "suggestion",
	"prefer-rest-params":             "suggestion",
	"prefer-template":                "suggestion",
	"preserve-caught-error":          "suggestion",
	"radix":                          "suggestion",
	"require-await":                  "suggestion",
	"vars-on-top":                    "suggestion",
	"yoda":                           "suggestion",

	"@typescript-eslint/array-type":                             "suggestion",
	"@typescript-eslint/consistent-generic-constructors":        "suggestion",
	"@typescript-eslint/consistent-indexed-object-style":        "suggestion",
	"@typescript-eslint/consistent-type-assertions":             "suggestion",
	"@typescript-eslint/consistent-type-imports":                "suggestion",
	"@typescript-eslint/default-param-last":                     "suggestion",
	"@typescript-eslint/dot-notation":                           "suggestion",
	"@typescript-eslint/method-signature-style":                 "suggestion",
	"@typescript-eslint/no-base-to-string":                      "suggestion",
	"@typescript-eslint/no-duplicate-type-constituents":         "suggestion",
	"@typescript-eslint/no-empty-object-type":                   "suggestion",
	"@typescript-eslint/no-explicit-any":                        "suggestion",
	"@typescript-eslint/no-extraneous-class":                    "suggestion",
	"@typescript-eslint/no-inferrable-types":                    "suggestion",
	"@typescript-eslint/no-meaningless-void-operator":           "suggestion",
	"@typescript-eslint/no-redundant-type-constituents":         "suggestion",
	"@typescript-eslint/no-shadow":                              "suggestion",
	"@typescript-eslint/no-this-alias":                          "suggestion",
	"@typescript-eslint/no-unnecessary-boolean-literal-compare": "suggestion",
	"@typescript-eslint/no-unnecessary-qualifier":               "suggestion",
	"@typescript-eslint/no-unnecessary-template-expression":     "suggestion",
	"@typescript-eslint/no-unnecessary-type-constraint":         "suggestion",
	"@typescript-eslint/no-unsafe-enum-comparison":              "suggestion",
	"@typescript-eslint/no-unused-expressions":                  "suggestion",
	"@typescript-eslint/no-useless-default-assignment":          "suggestion",
	"@typescript-eslint/prefer-as-const":                        "suggestion",
	"@typescript-eslint/prefer-for-of":                          "suggestion",
	"@typescript-eslint/prefer-function-type":                   "suggestion",
	"@typescript-eslint/prefer-includes":                        "suggestion",
	"@typescript-eslint/prefer-nullish-coalescing":              "suggestion",
	"@typescript-eslint/prefer-regexp-exec":                     "suggestion",
	"@typescript-eslint/prefer-return-this-type":                "suggestion",
	"@typescript-eslint/switch-exhaustiveness-check":            "suggestion",
	"@typescript-eslint/triple-slash-reference":                 "suggestion",
	"@typescript-eslint/unified-signatures":                     "suggestion",

	"@eslint-community/eslint-comments/require-description": "suggestion",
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

// checkCompilerFixturesOverride holds a project's compiler fixtures overrides to their fence. One block gives the
// ruling's reason, and every rule it names is off and is a style rule by cohere's metadata. One more gives
// nodeNamespaceReason and turns off nodeNamespaceRule alone. Each one's files are exactly compilerFixtureDirectories,
// each written as the whole directory relative to the project's settings file, and no file outside them falls under
// either.
func checkCompilerFixturesOverride(root string, project compilerFixtureProject, settings []byte) []string {
	cleaned := jsoncTrailingComma.ReplaceAll(jsoncComment.ReplaceAll(settings, nil), []byte("$1"))
	var document struct {
		Overrides []cohereOverride `json:"overrides"`
	}
	if unmarshalError := json.Unmarshal(cleaned, &document); unmarshalError != nil {
		return []string{fmt.Sprintf("%s doesn't parse: %v", project.settings, unmarshalError)}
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
		problems = append(problems, fixtureFilesProblems(root, project, style.Files)...)
		problems = append(problems, fixtureRulesProblems(style.Rules)...)
	}
	purpose, missing := overrideGiving(document.Overrides, nodeNamespaceReason, "the Node namespace reason")
	if missing != "" {
		return append(problems, missing)
	}
	problems = append(problems, fixtureFilesProblems(root, project, purpose.Files)...)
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

// fixtureFilesProblems reports a files list that isn't exactly compilerFixtureDirectories, each as "<directory>/**"
// written relative to the project's settings file, a listed directory that isn't in the tree, and any file in the tree
// a pattern matches outside the listed directories. The walk skips .git, node_modules and the cohere submodule, which
// ignorePatterns keeps out of every run.
func fixtureFilesProblems(root string, project compilerFixtureProject, files []string) []string {
	problems := []string{}
	settingsDirectory := path.Dir(project.settings)
	listed := map[string]bool{}
	for _, directory := range compilerFixtureDirectories {
		listed[directory] = true
	}
	named := map[string]bool{}
	for _, pattern := range files {
		written, isWhole := strings.CutSuffix(pattern, "/**")
		directory := path.Join(settingsDirectory, written)
		if !isWhole || strings.ContainsAny(written, "*?{[") || !listed[directory] ||
			written != relativeSlashPath(settingsDirectory, directory) {
			problems = append(problems, fmt.Sprintf("%s in %s isn't a directory compilerFixtureDirectories lists, "+
				"written as <directory>/** relative to %s", pattern, project.settings, settingsDirectory))
			continue
		}
		named[directory] = true
	}
	for _, directory := range compilerFixtureDirectories {
		if !named[directory] {
			problems = append(problems, fmt.Sprintf("%s is listed but %s's override doesn't name it", directory,
				project.settings))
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
		fromSettings := relativeSlashPath(settingsDirectory, relative)
		for _, pattern := range files {
			if globMatches(pattern, fromSettings) {
				problems = append(problems, fmt.Sprintf("%s falls under %s's compiler fixtures override (%s) "+
					"outside its directories", relative, project.settings, pattern))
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

// relativeSlashPath is target, a slash-separated path from the root, as seen from directory, another: how cohere
// sees a file from the directory of the settings file it reads.
func relativeSlashPath(directory, target string) string {
	relative, relativePathError := filepath.Rel(filepath.FromSlash(directory), filepath.FromSlash(target))
	if relativePathError != nil {
		return target
	}
	return filepath.ToSlash(relative)
}

// fixtureTsconfig is what a tsconfig.json says about which files are in its program.
type fixtureTsconfig struct {
	Files            []string `json:"files"`
	Include          []string `json:"include"`
	Exclude          []string `json:"exclude"`
	SourceExtensions []string `json:"sourceExtensions"`
}

// readFixtureTsconfig reads the tsconfig at tsconfig, a slash-separated path from root.
func readFixtureTsconfig(root, tsconfig string) (fixtureTsconfig, error) {
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(tsconfig)))
	if readError != nil {
		return fixtureTsconfig{}, readError
	}
	cleaned := jsoncTrailingComma.ReplaceAll(jsoncComment.ReplaceAll(content, nil), []byte("$1"))
	var configuration fixtureTsconfig
	if unmarshalError := json.Unmarshal(cleaned, &configuration); unmarshalError != nil {
		return fixtureTsconfig{}, fmt.Errorf("%s doesn't parse: %w", tsconfig, unmarshalError)
	}
	return configuration, nil
}

// names reports whether the tsconfig at tsconfig puts file, a slash-separated path from the root, in its program: a
// file of a TypeScript extension or one of its sourceExtensions, named under files, or under an include and no
// exclude. With neither files nor include, it includes everything below its directory, as tsc does. It reads no
// extends, which no tsconfig holding fixtures uses.
func (configuration fixtureTsconfig) names(tsconfig, file string) bool {
	extension := path.Ext(file)
	if extension != ".ts" && extension != ".tsx" && extension != ".mts" && extension != ".cts" &&
		!slices.Contains(configuration.SourceExtensions, extension) {
		return false
	}
	directory := path.Dir(tsconfig)
	for _, named := range configuration.Files {
		if path.Join(directory, named) == file {
			return true
		}
	}
	include := configuration.Include
	if include == nil && configuration.Files == nil {
		include = []string{"**/*"}
	}
	relative := relativeSlashPath(directory, file)
	reaches := func(patterns []string) bool {
		for _, pattern := range patterns {
			// A pattern reaches above the tsconfig's directory only by saying so: tsc's `**/*` never climbs.
			if strings.HasPrefix(relative, "../") && !strings.HasPrefix(pattern, "../") {
				continue
			}
			if globMatches(pattern, relative) || !strings.ContainsAny(pattern, "*?{[") &&
				strings.HasPrefix(relative, strings.TrimSuffix(pattern, "/")+"/") {
				return true
			}
		}
		return false
	}
	return reaches(include) && !reaches(configuration.Exclude)
}

// checkFixtureProjects holds the fence to the programs cohere lints. Every project in projects puts at least one file
// of every fenced directory in its program, since a pattern reaching none of a project's files is refused as vacuous
// there. And no other tsconfig.json in the tree puts a fenced file in its program, since that project's run would read
// a settings file with no fence and judge those fixtures by every rule. The walk skips what the fence walk skips.
func checkFixtureProjects(root string, projects []compilerFixtureProject) []string {
	fenced := []string{}
	for _, directory := range compilerFixtureDirectories {
		walkError := filepath.WalkDir(
			filepath.Join(root, filepath.FromSlash(directory)),
			func(walked string, entry fs.DirEntry, pathError error) error {
				if pathError != nil {
					return pathError
				}
				if entry.Type().IsRegular() {
					relative, relativePathError := filepath.Rel(root, walked)
					if relativePathError != nil {
						return relativePathError
					}
					fenced = append(fenced, filepath.ToSlash(relative))
				}
				return nil
			},
		)
		if walkError != nil {
			return []string{fmt.Sprintf("walking %s: %v", directory, walkError)}
		}
	}
	problems := []string{}
	known := map[string]bool{}
	for _, project := range projects {
		known[project.tsconfig] = true
		configuration, readError := readFixtureTsconfig(root, project.tsconfig)
		if readError != nil {
			problems = append(problems, readError.Error())
			continue
		}
		for _, directory := range compilerFixtureDirectories {
			holds := false
			for _, file := range fenced {
				if strings.HasPrefix(file, directory+"/") && configuration.names(project.tsconfig, file) {
					holds = true
					break
				}
			}
			if !holds {
				problems = append(problems, fmt.Sprintf("%s puts no file of %s in its program, so the fence's "+
					"pattern for it would reach nothing there, which cohere refuses as vacuous", project.tsconfig,
					directory))
			}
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
		if entry.Name() != "tsconfig.json" || known[relative] {
			return nil
		}
		configuration, readError := readFixtureTsconfig(root, relative)
		if readError != nil {
			// A tsconfig that doesn't parse is a fixture of its own (stage3's records inputs hold some), and no
			// project's run builds a program from it.
			return nil
		}
		for _, file := range fenced {
			if configuration.names(relative, file) {
				problems = append(problems, fmt.Sprintf("%s puts %s in its program, and no settings file "+
					"compilerFixtureProjects lists fences that project", relative, file))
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
	for _, project := range compilerFixtureProjects {
		settings, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(project.settings)))
		if readError != nil {
			test.Fatal(readError)
		}
		for _, problem := range checkCompilerFixturesOverride(root, project, settings) {
			test.Error(problem)
		}
	}
	for _, problem := range checkFixtureProjects(root, compilerFixtureProjects) {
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
	rootProject := compilerFixtureProject{settings: "Cohere.jsonc", tsconfig: "tsconfig.json"}
	problems := strings.Join(checkCompilerFixturesOverride(root, rootProject, []byte(settings)), "\n")
	for _, want := range []string{
		"internal/conformance/testdata/** in Cohere.jsonc isn't a directory compilerFixtureDirectories lists",
		"internal/*/testdata/** in Cohere.jsonc isn't a directory compilerFixtureDirectories lists",
		"internal/conformance/testdata/program.a falls under Cohere.jsonc's compiler fixtures override",
		"internal/load/testdata is listed but Cohere.jsonc's override doesn't name it",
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
	unreasonedProblems := strings.Join(checkCompilerFixturesOverride(root, rootProject, []byte(unreasoned)), "\n")
	if !strings.Contains(unreasonedProblems, "0 overrides give the compiler fixtures' reason") {
		test.Errorf("an override without the ruling's reason went unreported:\n%s", unreasonedProblems)
	}
}

// TestCohereCompilerFixturesProjectsCheckCanFail plants a nested project whose settings write the fence relative to
// the root rather than to their own directory, a project whose tsconfig puts no file of a fenced directory in its
// program, and a tsconfig no listed project is that puts a fixture in its program, and requires each to be reported,
// while the nested project's fence written relative to its own directory isn't.
func TestCohereCompilerFixturesProjectsCheckCanFail(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	files := map[string]string{
		"internal/load/testdata/loaded.a":        "console.log(1);\n",
		"internal/oracle/testdata/judged.a":      "console.log(2);\n",
		"internal/oracle/testdata/hosted.a":      "console.log(3);\n",
		"internal/oracle/testdata/notes.md":      "not a program\n",
		"tsconfig.json":                          `{"sourceExtensions": [".a"], "include": ["internal/oracle/testdata"]}`,
		"internal/host/tsconfig.json":            `{"sourceExtensions": [".a"], "files": ["../oracle/testdata/hosted.a"]}`,
		"internal/stray/tsconfig.json":           `{"sourceExtensions": [".a"], "files": ["../load/testdata/loaded.a"]}`,
		"internal/unparsed/tsconfig.json":        `{"files": [`,
		"internal/elsewhere/tsconfig.json":       `{"sourceExtensions": [".a"]}`,
		"internal/elsewhere/own.a":               "console.log(4);\n",
		"internal/oracle/testdata/deep/inner.ts": "export {};\n",
	}
	for name, content := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if mkdirError := os.MkdirAll(filepath.Dir(file), 0o755); mkdirError != nil {
			test.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(file, []byte(content), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	projects := []compilerFixtureProject{
		{settings: "Cohere.jsonc", tsconfig: "tsconfig.json"},
		{settings: "internal/host/Cohere.jsonc", tsconfig: "internal/host/tsconfig.json"},
	}
	problems := strings.Join(checkFixtureProjects(root, projects), "\n")
	for _, want := range []string{
		"tsconfig.json puts no file of internal/load/testdata in its program",
		"internal/host/tsconfig.json puts no file of internal/load/testdata in its program",
		"internal/stray/tsconfig.json puts internal/load/testdata/loaded.a in its program, and no settings file",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a project the fence misses went unreported: want %q in:\n%s", want, problems)
		}
	}
	for _, sound := range []string{"of internal/oracle/testdata", "internal/elsewhere", "internal/unparsed"} {
		if strings.Contains(problems, sound) {
			test.Errorf("a sound project, or %s, was reported:\n%s", sound, problems)
		}
	}

	reason, marshalError := json.Marshal(compilerFixturesReason + " " + compilerFixturesChoice + ".")
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	nested := `{"overrides": [{"files": ["../load/testdata/**", "internal/oracle/testdata/**"], "reason": ` +
		string(reason) + `, "rules": {"prefer-template": "off"}}]}`
	nestedProblems := strings.Join(checkCompilerFixturesOverride(root, projects[1], []byte(nested)), "\n")
	if !strings.Contains(nestedProblems, "internal/oracle/testdata/** in internal/host/Cohere.jsonc isn't a directory "+
		"compilerFixtureDirectories lists, written as <directory>/** relative to internal/host") {
		test.Errorf("a nested fence written relative to the root went unreported:\n%s", nestedProblems)
	}
	if strings.Contains(nestedProblems, "../load/testdata/** in") || strings.Contains(nestedProblems, "falls under") {
		test.Errorf("a nested fence written relative to its own directory was reported:\n%s", nestedProblems)
	}
}
