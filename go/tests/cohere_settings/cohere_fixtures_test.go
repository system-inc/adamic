package cohere_settings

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

	"github.com/system-inc/cohere/settings_file_reader"
)

// compilerFixtureDirectories are the directories the compiler fixtures overrides cover, each named whole: the programs
// the oracle and load tests compile and hold to Node or to a refusal. A directory joins the overrides only by being
// named here too, so the fence widens by a reviewed edit and never by a glob. go/compiler/lower/testdata holds fixtures
// of the same kind, but no tsconfig puts them in a program, so cohere lints none of them, and a pattern naming it would
// reach no file, which cohere refuses as a vacuous selector.
var compilerFixtureDirectories = []string{
	"go/compiler/load/testdata",
	"go/tests/oracle/testdata",
}

// compilerFixtureProject is a TypeScript project whose program holds compiler fixtures: the settings file its run
// reads, which is its own directory's Cohere.ts, and the tsconfig that names its files. cohere checks each project
// discovered under the root in a run of its own, given that project's directory, so a project reads only its own
// directory's Cohere.ts, resolves its patterns against that directory, and refuses an override pattern that reaches
// none of its program's files. So every project holding fixtures carries the fence in its own settings file, written
// relative to its own directory, and every fenced directory must hold a file of every such project's program.
type compilerFixtureProject struct {
	settings string
	tsconfig string
}

// compilerFixtureProjects are the projects whose programs hold the compiler fixtures: the root's, and the node
// project's, which names the fixtures that need Node's types, the ones the root tsconfig.json excludes.
var compilerFixtureProjects = []compilerFixtureProject{
	{settings: rootSettingsFile, tsconfig: "tsconfig.json"},
	{settings: nodeProjectSettings, tsconfig: "go/compiler/load/projects/node/tsconfig.json"},
}

// compilerFixturesReason is the sentence Kirk's ruling gives for the override (Dec 3, #h2c34ad), held verbatim, and
// compilerFixturesChoice says why the override was chosen over a comment on each line.
const (
	compilerFixturesReason = "these files exist so the compiler meets one construct each, and style rewrites " +
		"would quietly stop the test covering it."
	compilerFixturesChoice = "Kirk chose this over a comment on each line, because a thousand ignore lines would " +
		"move the line numbers and bytes those tests pin"
)

// programIsTheTestReason is the sentence Kirk's ruling gives for turning the problem and correctness rules off on the
// compiler fixtures (Dec 4, #h2c34ad), held verbatim, and problemBlockMarker and correctnessBlockMarker tell the two
// blocks that carry it apart.
const (
	programIsTheTestReason = "a compiler fixture's program is its test, its correctness is proven by the oracle " +
		"against Node, and any rewrite stops it covering what it covered"
	problemBlockMarker     = "Off here are the rules cohere's metadata calls problem"
	correctnessBlockMarker = "Off here are cohere's house correctness rules"
)

// adamicVerdictReason is the sentence Adamic's ruling gives for turning the adamic/* rules off on the compiler fixtures
// (Dec 4, #h2c34ad), held verbatim, and adamicBlockMarker tells the block that carries it.
const (
	adamicVerdictReason = "for a compiler fixture, what's tested is the compiler's own verdict on the construct " +
		"(refused, NotYet, or output equal to Node's), and the oracle pins that verdict"
	adamicBlockMarker = "Off here are the adamic/* rules"
)

// nodeNamespaceRule is the one rule off on the compiler fixtures that isn't style by cohere's metadata: its category
// is import. It's off by purpose, in a block of its own whose reason says nodeNamespaceReason (Adamic's ruling, Dec 3,
// #h2c34ad), so the style block stays held to style alone.
const (
	nodeNamespaceRule   = "nexus/import-require-node-namespace"
	nodeNamespaceReason = "how a program names a Node module is a construct the lowering meets"
)

// unusedDisableCheck is the linter's own check for a disable comment that silences nothing, keyed in rules as a rule
// is. A disable comment in a compiler fixture names a rule the blocks above already turn off there, so the check reads
// it as unused, and removing it would move the lines the tests pin. It's off on the fixtures alone, in a block of its
// own whose reason says unusedDisableReason (Adamic's ruling, Dec 15, #190qn17), and stays on for every other file.
const (
	unusedDisableCheck  = "unused-disable"
	unusedDisableReason = "a disable comment in a fixture names a rule the blocks above already turn off here"
)

// portedRuleTypes are the ported rules the fence may turn off, each with the meta.type its upstream gives it, read from
// the versions cohere ports (internal/typescript_language/option_schema/schemas.json's generatedFrom at cohere
// aba50ec7a and at 67490293): eslint 10.8.1's lib/rules for a core rule, @typescript-eslint/eslint-plugin 8.71.0's
// dist/rules for a typescript-eslint one, @eslint-community/eslint-plugin-eslint-comments 4.8.1's lib/rules for an
// eslint-comments one. cohere records no meta.type of its own, so the upstream's is the metadata. Suggestion and layout
// are the style class, and problem the problem class (fenceRuleClass); a rule joins a fence block with its upstream
// type written here, and only the block of its own class takes it.
var portedRuleTypes = map[string]string{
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
	"no-sequences":                   "suggestion",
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

	"constructor-super":             "problem",
	"no-constant-binary-expression": "problem",
	"no-constant-condition":         "problem",
	"no-debugger":                   "problem",
	"no-duplicate-case":             "problem",
	"no-empty-pattern":              "problem",
	"no-fallthrough":                "problem",
	"no-loss-of-precision":          "problem",
	"no-prototype-builtins":         "problem",
	"no-self-assign":                "problem",
	"no-self-compare":               "problem",
	"no-template-curly-in-string":   "problem",
	"no-this-before-super":          "problem",
	"no-unassigned-vars":            "problem",
	"no-unmodified-loop-condition":  "problem",
	"no-unreachable-loop":           "problem",
	"no-unsafe-finally":             "problem",
	"no-unsafe-optional-chaining":   "problem",
	"no-use-before-define":          "problem",
	"no-useless-assignment":         "problem",
	"no-useless-backreference":      "problem",
	"use-isnan":                     "problem",

	"@typescript-eslint/await-thenable":                      "problem",
	"@typescript-eslint/ban-ts-comment":                      "problem",
	"@typescript-eslint/class-literal-property-style":        "problem",
	"@typescript-eslint/no-confusing-non-null-assertion":     "problem",
	"@typescript-eslint/no-confusing-void-expression":        "problem",
	"@typescript-eslint/no-deprecated":                       "problem",
	"@typescript-eslint/no-duplicate-enum-values":            "problem",
	"@typescript-eslint/no-floating-promises":                "problem",
	"@typescript-eslint/no-import-type-side-effects":         "problem",
	"@typescript-eslint/no-misused-promises":                 "problem",
	"@typescript-eslint/no-misused-spread":                   "problem",
	"@typescript-eslint/no-mixed-enums":                      "problem",
	"@typescript-eslint/no-non-null-asserted-optional-chain": "problem",
	"@typescript-eslint/no-non-null-assertion":               "problem",
	"@typescript-eslint/no-require-imports":                  "problem",
	"@typescript-eslint/no-unnecessary-type-parameters":      "problem",
	"@typescript-eslint/no-unsafe-argument":                  "problem",
	"@typescript-eslint/no-unsafe-assignment":                "problem",
	"@typescript-eslint/no-unsafe-call":                      "problem",
	"@typescript-eslint/no-unsafe-declaration-merging":       "problem",
	"@typescript-eslint/no-unsafe-function-type":             "problem",
	"@typescript-eslint/no-unsafe-member-access":             "problem",
	"@typescript-eslint/no-unsafe-unary-minus":               "problem",
	"@typescript-eslint/no-unused-private-class-members":     "problem",
	"@typescript-eslint/no-unused-vars":                      "problem",
	"@typescript-eslint/no-wrapper-object-types":             "problem",
	"@typescript-eslint/only-throw-error":                    "problem",
	"@typescript-eslint/require-array-sort-compare":          "problem",
	"@typescript-eslint/restrict-plus-operands":              "problem",
	"@typescript-eslint/restrict-template-expressions":       "problem",
	"@typescript-eslint/return-await":                        "problem",
	"@typescript-eslint/strict-void-return":                  "problem",
	"@typescript-eslint/unbound-method":                      "problem",
}

// houseStyleRule is a house rule in the consistency category of cohere's naming scheme (policy/RuleNaming.json:
// "One house spelling for names, comments, folders and syntax, where two forms would work"), the house's style.
// adamic's rules are named outside the scheme and are never style.
var houseStyleRule = regexp.MustCompile(`^(nexus|structure|base)/consistency-[a-z-]+$`)

// houseCorrectnessRule is a house rule in the correctness category of cohere's naming scheme ("Code that compiles but
// doesn't do what it reads as doing"), the correctness class.
var houseCorrectnessRule = regexp.MustCompile(`^(nexus|structure|base)/correctness-[a-z-]+$`)

// houseBehaviorRule is a house rule in the concurrency or performance category of cohere's naming scheme ("Work that
// interleaves", "Cost the code pays for nothing"), rules that judge a program's behavior, which the problem block takes
// with the ported problems (Adamic's ruling, Dec 4, #h2c34ad).
var houseBehaviorRule = regexp.MustCompile(`^(nexus|structure|base)/(concurrency|performance)-[a-z-]+$`)

// adamicRule is one of the adamic namespace's rules, the soundness holes tsc leaves open and Adamic closes, the adamic
// class.
var adamicRule = regexp.MustCompile(`^adamic/[a-z-]+$`)

// fenceRuleClass is the class cohere's metadata gives a rule the fence may turn off: style for a house consistency rule
// or a ported suggestion or layout, problem for a ported problem or a house concurrency or performance rule,
// correctness for a house correctness rule, adamic for an adamic/* rule, and empty for any other rule, which no fence
// block may turn off.
func fenceRuleClass(name string) string {
	switch {
	case houseStyleRule.MatchString(name):
		return "style"
	case houseCorrectnessRule.MatchString(name):
		return "correctness"
	case houseBehaviorRule.MatchString(name):
		return "problem"
	case adamicRule.MatchString(name):
		return "adamic"
	}
	switch portedRuleTypes[name] {
	case "suggestion", "layout":
		return "style"
	case "problem":
		return "problem"
	}
	return ""
}

// cohereOverride is one entry of Cohere.ts's overrides, in the shape cohere's settings loader reads (rawOverride).
type cohereOverride struct {
	Files  []string                   `json:"files"`
	Rules  map[string]json.RawMessage `json:"rules"`
	Reason string                     `json:"reason"`
}

// checkCompilerFixturesOverride holds a project's compiler fixtures overrides to their fence. One block gives the
// ruling's reason, and every rule it names is off and is a style rule by cohere's metadata. Two more give
// programIsTheTestReason, and every rule each names is off and of its class, problem or correctness. One more gives
// adamicVerdictReason, and every rule it names is off and an adamic/* rule. One more gives nodeNamespaceReason and
// turns off nodeNamespaceRule alone, and one more gives unusedDisableReason and turns off unusedDisableCheck alone.
// Each one's files are exactly compilerFixtureDirectories, each written as the whole directory relative to the
// project's settings file, and no file outside them falls under any. No other block, and not the settings' own rules,
// turns unusedDisableCheck off, so every file outside the fixtures keeps it.
func checkCompilerFixturesOverride(root string, project compilerFixtureProject, settings []byte) []string {
	read, readError := readCohereSettings(settings, project.settings)
	if readError != nil {
		return []string{fmt.Sprintf("%s: %v", project.settings, readError)}
	}
	overrides := read.Overrides
	problems := []string{}
	style, missing := overrideGiving(overrides, compilerFixturesReason, "the compiler fixtures' reason")
	if missing != "" {
		problems = append(problems, missing)
	} else {
		if !strings.Contains(style.Reason, compilerFixturesChoice) {
			problems = append(problems, "the compiler fixtures override's reason doesn't say why it was chosen over a "+
				"comment on each line")
		}
		problems = append(problems, fixtureFilesProblems(root, project, style.Files)...)
		problems = append(problems, fixtureRulesProblems(style.Rules, "style")...)
	}
	kirk := "Kirk's ruling that a compiler fixture's program is its test"
	for _, block := range []struct{ marker, class, reason, ruling string }{
		{problemBlockMarker, "problem", programIsTheTestReason, kirk},
		{correctnessBlockMarker, "correctness", programIsTheTestReason, kirk},
		{
			adamicBlockMarker,
			"adamic",
			adamicVerdictReason,
			"Adamic's ruling that the oracle pins the compiler's verdict",
		},
	} {
		classed, classedMissing := overrideGiving(overrides, block.marker, "the "+block.class+" block's reason")
		if classedMissing != "" {
			problems = append(problems, classedMissing)
			continue
		}
		if !strings.Contains(classed.Reason, block.reason) {
			problems = append(problems, fmt.Sprintf("the %s block's reason doesn't give %s", block.class, block.ruling))
		}
		problems = append(problems, fixtureFilesProblems(root, project, classed.Files)...)
		problems = append(problems, fixtureRulesProblems(classed.Rules, block.class)...)
	}
	for _, block := range []struct{ reason, described, rule string }{
		{nodeNamespaceReason, "the Node namespace", nodeNamespaceRule},
		{unusedDisableReason, "the unused-disable", unusedDisableCheck},
	} {
		purpose, purposeMissing := overrideGiving(overrides, block.reason, block.described+" reason")
		if purposeMissing != "" {
			problems = append(problems, purposeMissing)
			continue
		}
		problems = append(problems, fixtureFilesProblems(root, project, purpose.Files)...)
		for name, setting := range purpose.Rules {
			if name != block.rule || !bytes.Equal(bytes.TrimSpace(setting), []byte(`"off"`)) {
				problems = append(problems, fmt.Sprintf("%s override sets %s to %s, where it turns off %s alone",
					block.described, name, setting, block.rule))
			}
		}
		if _, named := purpose.Rules[block.rule]; !named {
			problems = append(problems, fmt.Sprintf("%s override doesn't name %s", block.described, block.rule))
		}
	}
	if _, named := read.Rules[unusedDisableCheck]; named {
		problems = append(problems, fmt.Sprintf("%s's own rules set %s, which stays on outside the compiler "+
			"fixtures' block", project.settings, unusedDisableCheck))
	}
	for _, override := range overrides {
		if _, named := override.Rules[unusedDisableCheck]; named && !strings.Contains(override.Reason,
			unusedDisableReason) {
			problems = append(problems, fmt.Sprintf("an override of %s over %s sets %s, which stays on outside the "+
				"compiler fixtures' block", project.settings, strings.Join(override.Files, ", "), unusedDisableCheck))
		}
	}
	return problems
}

// cohereSettings is what the fence reads of a settings file: its own rules and its overrides, in order.
type cohereSettings struct {
	Rules     map[string]json.RawMessage `json:"rules"`
	Overrides []cohereOverride           `json:"overrides"`
}

// readCohereSettings reads settings, the contents of the settings file named settingsFile.
func readCohereSettings(settings []byte, settingsFile string) (cohereSettings, error) {
	settingsJson, readError := settings_file_reader.Read(settings, settingsFile)
	if readError != nil {
		return cohereSettings{}, fmt.Errorf("the settings don't read: %w", readError)
	}
	var document cohereSettings
	if unmarshalError := json.Unmarshal(settingsJson, &document); unmarshalError != nil {
		return cohereSettings{}, fmt.Errorf("the settings don't parse: %w", unmarshalError)
	}
	return document, nil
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
			if relative == ".git" || relative == "libraries/cohere" || entry.Name() == "node_modules" {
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
			if relative == ".git" || relative == "libraries/cohere" || entry.Name() == "node_modules" {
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

// fixtureRulesProblems reports a rule a fence block sets to anything but off, and one whose class by cohere's metadata
// (fenceRuleClass) isn't the block's: one of another class, and one with no class, as a ported rule whose upstream
// type portedRuleTypes doesn't record has.
func fixtureRulesProblems(rules map[string]json.RawMessage, class string) []string {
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
		switch found := fenceRuleClass(name); found {
		case class:
		case "":
			problems = append(problems, fmt.Sprintf("%s isn't %s rule by cohere's metadata, which gives it no class "+
				"the fence turns off, so the compiler fixtures' %s block can't turn it off", name, classArticle(class),
				class))
		default:
			problems = append(problems, fmt.Sprintf("%s isn't %s rule by cohere's metadata, which classes it %s, so "+
				"the compiler fixtures' %s block can't turn it off", name, classArticle(class), found, class))
		}
	}
	if len(names) == 0 {
		problems = append(problems, fmt.Sprintf("the compiler fixtures' %s block names no rule", class))
	}
	return problems
}

// classArticle is a class's name with its article, for a sentence: a style, an adamic.
func classArticle(class string) string {
	if strings.HasPrefix(class, "a") {
		return "an " + class
	}
	return "a " + class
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
	// fixtureFilesProblems walks every path of the tree, .git, node_modules and the cohere submodule aside, for a
	// file an override's pattern matches outside its listed directories.
	// Reads: Cohere.ts
	// Reads: tsconfig.json
	// Reads: go/compiler/load/projects/node/Cohere.ts
	// Reads: go/compiler/load/projects/node/tsconfig.json
	// Reads paths: *
	root, absolutePathError := filepath.Abs("../../..")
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
// rules that aren't style in the style block, a second rule in the Node namespace block, an unused-disable block
// widened past the fixtures with a second rule in it, unused-disable turned off by another block and by the settings'
// own rules, and the unused-disable block dropped, and requires each to be reported, while the sound entries beside
// them aren't.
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
	writeFile("go/internal/conformance/testdata/program.a")
	writeFile("go/internal/own/code.a")
	reason, marshalError := json.Marshal(compilerFixturesReason + " " + compilerFixturesChoice + ".")
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	purposeReason, purposeMarshalError := json.Marshal(nodeNamespaceReason + ".")
	if purposeMarshalError != nil {
		test.Fatal(purposeMarshalError)
	}
	unusedReason, unusedMarshalError := json.Marshal(unusedDisableReason + ".")
	if unusedMarshalError != nil {
		test.Fatal(unusedMarshalError)
	}
	settings := `{
    // a comment, as Cohere.ts may hold
    "rules": {"` + unusedDisableCheck + `": "warn"},
    "overrides": [
        {
            "files": [
                "go/tests/oracle/testdata/**",
                "go/compiler/lower/testdata/**",
                "go/internal/conformance/testdata/**",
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
            "files": ["go/compiler/load/testdata/**", "go/compiler/lower/testdata/**", "go/tests/oracle/testdata/**"],
            "reason": ` + string(purposeReason) + `,
            "rules": {"` + nodeNamespaceRule + `": "off", "no-debugger": "off"},
        },
        {
            "files": ["go/compiler/load/testdata/**", "go/tests/oracle/testdata/**", "go/internal/own/**"],
            "reason": ` + string(unusedReason) + `,
            "rules": {"` + unusedDisableCheck + `": "off", "no-useless-call": "off"},
        },
        {
            "files": ["go/internal/conformance/**"],
            "reason": "conformance fixtures, which no ruling fences",
            "rules": {"` + unusedDisableCheck + `": "off"},
        },
    ],
}`
	rootProject := compilerFixtureProject{settings: rootSettingsFile, tsconfig: "tsconfig.json"}
	problems := strings.Join(checkCompilerFixturesOverride(root, rootProject, cohereTypeScript(settings)), "\n")
	for _, want := range []string{
		"go/internal/conformance/testdata/** in Cohere.ts isn't a directory compilerFixtureDirectories lists",
		"internal/*/testdata/** in Cohere.ts isn't a directory compilerFixtureDirectories lists",
		"go/internal/conformance/testdata/program.a falls under Cohere.ts's compiler fixtures override",
		"go/compiler/load/testdata is listed but Cohere.ts's override doesn't name it",
		"no-self-compare isn't a style rule",
		"adamic/no-unchecked-cast isn't a style rule",
		"nexus/correctness-no-caller-data-mutation isn't a style rule",
		"@typescript-eslint/dot-notation is set to \"warn\"",
		nodeNamespaceRule + " isn't a style rule",
		"the Node namespace override sets no-debugger to \"off\"",
		"go/internal/own/** in Cohere.ts isn't a directory compilerFixtureDirectories lists",
		"go/internal/own/code.a falls under Cohere.ts's compiler fixtures override",
		"the unused-disable override sets no-useless-call to \"off\", where it turns off unused-disable alone",
		"an override of Cohere.ts over go/internal/conformance/** sets unused-disable",
		"Cohere.ts's own rules set unused-disable",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a broken fence went unreported: want %q in:\n%s", want, problems)
		}
	}
	for _, sound := range []string{"prefer-template", "nexus/consistency-no-enum", "go/tests/oracle/testdata/**"} {
		if strings.Contains(problems, sound+" ") {
			test.Errorf("a sound entry, %s, was reported:\n%s", sound, problems)
		}
	}
	unreasoned := strings.Replace(settings, compilerFixturesReason, "these files are fixtures.", 1)
	unreasonedProblems := strings.Join(checkCompilerFixturesOverride(root, rootProject, cohereTypeScript(unreasoned)),
		"\n")
	if !strings.Contains(unreasonedProblems, "0 overrides give the compiler fixtures' reason") {
		test.Errorf("an override without the ruling's reason went unreported:\n%s", unreasonedProblems)
	}
	dropped := strings.Replace(settings, unusedDisableReason, "unused comments in fixtures.", 1)
	droppedProblems := strings.Join(checkCompilerFixturesOverride(root, rootProject, cohereTypeScript(dropped)), "\n")
	if !strings.Contains(droppedProblems, "0 overrides give the unused-disable reason") {
		test.Errorf("a fence without its unused-disable block went unreported:\n%s", droppedProblems)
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
		"go/compiler/load/testdata/loaded.a":     "console.log(1);\n",
		"go/tests/oracle/testdata/judged.a":      "console.log(2);\n",
		"go/tests/oracle/testdata/hosted.a":      "console.log(3);\n",
		"go/tests/oracle/testdata/notes.md":      "not a program\n",
		"tsconfig.json":                          `{"sourceExtensions": [".a"], "include": ["go/tests/oracle/testdata"]}`,
		"go/internal/host/tsconfig.json":         `{"sourceExtensions": [".a"], "files": ["../../tests/oracle/testdata/hosted.a"]}`,
		"go/internal/stray/tsconfig.json":        `{"sourceExtensions": [".a"], "files": ["../../compiler/load/testdata/loaded.a"]}`,
		"go/internal/unparsed/tsconfig.json":     `{"files": [`,
		"go/internal/elsewhere/tsconfig.json":    `{"sourceExtensions": [".a"]}`,
		"go/internal/elsewhere/own.a":            "console.log(4);\n",
		"go/tests/oracle/testdata/deep/inner.ts": "export {};\n",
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
		{settings: rootSettingsFile, tsconfig: "tsconfig.json"},
		{settings: "go/internal/host/Cohere.ts", tsconfig: "go/internal/host/tsconfig.json"},
	}
	problems := strings.Join(checkFixtureProjects(root, projects), "\n")
	for _, want := range []string{
		"tsconfig.json puts no file of go/compiler/load/testdata in its program",
		"go/internal/host/tsconfig.json puts no file of go/compiler/load/testdata in its program",
		"go/internal/stray/tsconfig.json puts go/compiler/load/testdata/loaded.a in its program, and no settings file",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a project the fence misses went unreported: want %q in:\n%s", want, problems)
		}
	}
	for _, sound := range []string{"of go/tests/oracle/testdata", "go/internal/elsewhere", "go/internal/unparsed"} {
		if strings.Contains(problems, sound) {
			test.Errorf("a sound project, or %s, was reported:\n%s", sound, problems)
		}
	}

	reason, marshalError := json.Marshal(compilerFixturesReason + " " + compilerFixturesChoice + ".")
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	nested := `{"overrides": [{"files": ["../../compiler/load/testdata/**", "go/tests/oracle/testdata/**"], ` +
		`"reason": ` + string(reason) + `, "rules": {"prefer-template": "off"}}]}`
	nestedProblems := strings.Join(checkCompilerFixturesOverride(root, projects[1], cohereTypeScript(nested)), "\n")
	if !strings.Contains(
		nestedProblems,
		"go/tests/oracle/testdata/** in go/internal/host/Cohere.ts isn't a directory "+
			"compilerFixtureDirectories lists, written as <directory>/** relative to go/internal/host",
	) {
		test.Errorf("a nested fence written relative to the root went unreported:\n%s", nestedProblems)
	}
	if strings.Contains(nestedProblems, "../../compiler/load/testdata/** in") ||
		strings.Contains(nestedProblems, "falls under") {
		test.Errorf("a nested fence written relative to its own directory was reported:\n%s", nestedProblems)
	}
}

// TestCohereCompilerFixturesClassBlocksCheckCanFail plants each way a class block breaks: a correctness block and an
// adamic block each reaching a directory outside the fence, a problem rule whose upstream type isn't recorded, an
// adamic/* rule in the problem block, a problem rule in the correctness block, a style rule in the adamic block, and a
// class block without its ruling's sentence, and requires each to be reported, while the sound rules beside them
// aren't.
func TestCohereCompilerFixturesClassBlocksCheckCanFail(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for _, name := range []string{
		"go/compiler/load/testdata/loaded.a",
		"go/tests/oracle/testdata/judged.a",
		"go/internal/conformance/testdata/outside.a",
		"go/internal/worker/testdata/beyond.a",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if mkdirError := os.MkdirAll(filepath.Dir(file), 0o755); mkdirError != nil {
			test.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(file, []byte("console.log(1);\n"), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	quoted := func(text string) string {
		encoded, marshalError := json.Marshal(text)
		if marshalError != nil {
			test.Fatal(marshalError)
		}
		return string(encoded)
	}
	fence := `["go/compiler/load/testdata/**", "go/tests/oracle/testdata/**"]`
	settings := `{
    "overrides": [
        {"files": ` + fence + `, "reason": ` + quoted(compilerFixturesReason+" "+compilerFixturesChoice+".") + `,
         "rules": {"prefer-template": "off"}},
        {"files": ` + fence + `, "reason": ` + quoted(nodeNamespaceReason+".") + `,
         "rules": {"` + nodeNamespaceRule + `": "off"}},
        {"files": ` + fence + `, "reason": ` + quoted(problemBlockMarker+", without the ruling's sentence.") + `,
         "rules": {"no-self-compare": "off", "no-dupe-keys": "off", "adamic/no-unchecked-cast": "off"}},
        {"files": ["go/compiler/load/testdata/**", "go/tests/oracle/testdata/**", "go/internal/conformance/testdata/**"],
         "reason": ` + quoted(programIsTheTestReason+". "+correctnessBlockMarker+".") + `,
         "rules": {"nexus/correctness-no-caller-data-mutation": "off", "no-unreachable-loop": "off"}},
        {"files": ["go/compiler/load/testdata/**", "go/tests/oracle/testdata/**", "go/internal/worker/testdata/**"],
         "reason": ` + quoted(adamicVerdictReason+". "+adamicBlockMarker+".") + `,
         "rules": {"adamic/no-type-predicate": "off", "prefer-const": "off"}},
    ],
}`
	rootProject := compilerFixtureProject{settings: rootSettingsFile, tsconfig: "tsconfig.json"}
	problems := strings.Join(checkCompilerFixturesOverride(root, rootProject, cohereTypeScript(settings)), "\n")
	for _, want := range []string{
		"go/internal/conformance/testdata/** in Cohere.ts isn't a directory compilerFixtureDirectories lists",
		"go/internal/conformance/testdata/outside.a falls under Cohere.ts's compiler fixtures override",
		"no-dupe-keys isn't a problem rule by cohere's metadata, which gives it no class",
		"adamic/no-unchecked-cast isn't a problem rule by cohere's metadata, which classes it adamic",
		"go/internal/worker/testdata/** in Cohere.ts isn't a directory compilerFixtureDirectories lists",
		"go/internal/worker/testdata/beyond.a falls under Cohere.ts's compiler fixtures override",
		"prefer-const isn't an adamic rule by cohere's metadata, which classes it style",
		"no-unreachable-loop isn't a correctness rule by cohere's metadata, which classes it problem",
		"the problem block's reason doesn't give Kirk's ruling",
	} {
		if !strings.Contains(problems, want) {
			test.Errorf("a broken class block went unreported: want %q in:\n%s", want, problems)
		}
	}
	for _, sound := range []string{"no-self-compare", "nexus/correctness-no-caller-data-mutation", "prefer-template",
		"adamic/no-type-predicate", "correctness block's reason", "adamic block's reason"} {
		if strings.Contains(problems, sound) {
			test.Errorf("a sound part of a class block, %s, was reported:\n%s", sound, problems)
		}
	}
}
