package release

// The release workflow's safety rules, held here so a later edit of .github/workflows/release.yml can't loosen one
// without a test failing (the release road's contract, point 3). It is a package of its own, beside build.sh and the
// series file it holds the workflow to, with no Go but its test, as cloud's own tests are.
//
// The module has no YAML library: go.mod requires cohere, typescript-go's shims and golang.org/x/tools, and none of
// them parses YAML, so the rules read the workflow line by line, by indentation, which is how YAML nests: a key's block
// is every line after it indented deeper. The workflow is written in the plain block style these rules read, and a rule
// that meets another style fails rather than guessing.
//
// A rule that has never refused anything hasn't been shown to read the workflow, so each is run against mutants of the
// real file, each an edit that loosens exactly what its rule holds, and must refuse every one. A mutant names its text
// in the workflow, and when the workflow changes under it the test says so, so the mutant moves with the text.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// workflowPath is the release workflow, from this package's directory, where go test runs. cloud/fast-gate/executors.txt
// keys this package on it, so an edit of the workflow alone reruns these rules.
// Reads: .github/workflows/release.yml
var workflowPath = filepath.Join("..", "..", ".github", "workflows", "release.yml")

// workflowLine is one line of the workflow: its number from 1, its indentation in spaces, and its text after them.
type workflowLine struct {
	number int
	indent int
	text   string
}

func readLines(source string) []workflowLine {
	raws := strings.Split(source, "\n")
	lines := make([]workflowLine, 0, len(raws))
	for index, raw := range raws {
		raw = strings.TrimRight(raw, " \t\r")
		text := strings.TrimLeft(raw, " ")
		lines = append(lines, workflowLine{number: index + 1, indent: len(raw) - len(text), text: text})
	}
	return lines
}

// structural is whether the line is YAML's own, not blank and not a comment.
func (line workflowLine) structural() bool {
	return line.text != "" && !strings.HasPrefix(line.text, "#")
}

var mappingKeyPattern = regexp.MustCompile(`^(- )?([A-Za-z0-9_.'"-]+):(?:[ \t]+(.*))?$`)

// mappingKey reads a line as `key: value` or `- key: value`: the key with its quotes taken off, so a quoted "on" is
// still on, the value as written, and the column the key starts at.
func mappingKey(line workflowLine) (key string, value string, column int, ok bool) {
	match := mappingKeyPattern.FindStringSubmatch(line.text)
	if match == nil {
		return "", "", 0, false
	}
	return strings.Trim(match[2], `"'`), match[3], line.indent + len(match[1]), true
}

// withoutComment is a value without a trailing `# ...` comment.
func withoutComment(value string) string {
	before, _, _ := strings.Cut(value, " #")
	return before
}

// blockEnd is the index just past the block under lines[at]: every line after it until the first structural one at
// column or shallower. Blank and comment lines inside it are the block's.
func blockEnd(lines []workflowLine, at int, column int) int {
	end := at + 1
	for end < len(lines) && (!lines[end].structural() || lines[end].indent > column) {
		end++
	}
	return end
}

// childKeys are the keys of a block's shallowest structural lines, or a line's whole text where it holds no key.
func childKeys(block []workflowLine) []string {
	column := -1
	for _, line := range block {
		if line.structural() && (column == -1 || line.indent < column) {
			column = line.indent
		}
	}
	var keys []string
	for _, line := range block {
		if !line.structural() || line.indent != column {
			continue
		}
		key, _, _, ok := mappingKey(line)
		if !ok {
			key = line.text
		}
		keys = append(keys, key)
	}
	return keys
}

// topLevel is every index of a column-0 key named name.
func topLevel(lines []workflowLine, name string) []int {
	var indexes []int
	for index, line := range lines {
		if key, _, _, ok := mappingKey(line); ok && line.indent == 0 && key == name {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// jobRange is one job under jobs:, from its name's line to just past its block.
type jobRange struct {
	name  string
	start int
	end   int
}

func jobRanges(lines []workflowLine) []jobRange {
	var ranges []jobRange
	for _, jobs := range topLevel(lines, "jobs") {
		end := blockEnd(lines, jobs, 0)
		column := -1
		for _, line := range lines[jobs+1 : end] {
			if line.structural() {
				column = line.indent
				break
			}
		}
		for at := jobs + 1; at < end; at++ {
			name, _, _, ok := mappingKey(lines[at])
			if ok && lines[at].indent == column {
				ranges = append(ranges, jobRange{name: name, start: at, end: blockEnd(lines, at, column)})
			}
		}
	}
	return ranges
}

// jobOf names the job holding lines[index], or "" outside every job.
func jobOf(ranges []jobRange, index int) string {
	for _, job := range ranges {
		if index >= job.start && index < job.end {
			return job.name
		}
	}
	return ""
}

// jobNeeds is a job's needs, written inline (`needs: [plan, draft]` or `needs: plan`) or as a block of `- name` items.
func jobNeeds(lines []workflowLine, job jobRange) []string {
	column := -1
	for _, line := range lines[job.start+1 : job.end] {
		if line.structural() {
			column = line.indent
			break
		}
	}
	for at := job.start + 1; at < job.end; at++ {
		key, value, _, ok := mappingKey(lines[at])
		if !ok || lines[at].indent != column || key != "needs" {
			continue
		}
		var names []string
		value = strings.TrimSpace(withoutComment(value))
		if value == "" {
			for _, item := range lines[at+1 : blockEnd(lines, at, column)] {
				if item.structural() && strings.HasPrefix(item.text, "- ") {
					names = append(names, strings.TrimSpace(strings.TrimPrefix(item.text, "- ")))
				}
			}
			return names
		}
		for _, name := range strings.Split(strings.Trim(value, "[]"), ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		return names
	}
	return nil
}

// onlyDispatchViolations holds that the one trigger is workflow_dispatch: never push, pull_request or
// pull_request_target, so a release is only ever a dispatcher's decision, made with Loom's sums in hand.
func onlyDispatchViolations(lines []workflowLine) []string {
	var violations []string
	triggers := topLevel(lines, "on")
	if len(triggers) != 1 {
		violations = append(violations, fmt.Sprintf("the workflow has %d top-level on: keys, and holds exactly one", len(triggers)))
	}
	for _, index := range triggers {
		_, value, _, _ := mappingKey(lines[index])
		if value = strings.TrimSpace(withoutComment(value)); value != "" {
			violations = append(violations, fmt.Sprintf("line %d: on: is %q inline, where its one trigger is a block holding workflow_dispatch", lines[index].number, value))
			continue
		}
		names := childKeys(lines[index+1 : blockEnd(lines, index, 0)])
		if len(names) != 1 || names[0] != "workflow_dispatch" {
			violations = append(violations, fmt.Sprintf("line %d: on: names %v, and workflow_dispatch is the only trigger", lines[index].number, names))
		}
	}
	return violations
}

// topLevelPermissionsViolations holds `permissions: {}` at the top, so no job gets a permission it doesn't name.
// Without it every job gets the repository's default token permission, which on adamic is write.
func topLevelPermissionsViolations(lines []workflowLine) []string {
	var violations []string
	permissions := topLevel(lines, "permissions")
	if len(permissions) != 1 {
		violations = append(violations, fmt.Sprintf("the workflow has %d top-level permissions keys, and holds exactly one, {}", len(permissions)))
	}
	for _, index := range permissions {
		_, value, _, _ := mappingKey(lines[index])
		if value = strings.TrimSpace(withoutComment(value)); value != "{}" {
			violations = append(violations, fmt.Sprintf("line %d: the top-level permissions are %q, and are {}", lines[index].number, value))
		}
		if scopes := childKeys(lines[index+1 : blockEnd(lines, index, 0)]); len(scopes) != 0 {
			violations = append(violations, fmt.Sprintf("line %d: the top-level permissions grant %v, and grant nothing", lines[index].number, scopes))
		}
	}
	return violations
}

// runInterpolationViolations holds that no run: script holds an expression. GitHub pastes an expression's value into
// the script before the shell reads it, so `${{ inputs.notes }}` there runs the notes as shell, and the same goes for
// `${{ github.event.* }}` and for a job's outputs. Inputs and outputs reach the shell through env: instead, as values.
// The rule is every `${{`, not only those two, since an output carries an input's text as readily.
func runInterpolationViolations(lines []workflowLine) []string {
	var violations []string
	scripts := 0
	for index, line := range lines {
		key, value, column, ok := mappingKey(line)
		if !ok || key != "run" {
			continue
		}
		scripts++
		script := append([]workflowLine{{number: line.number, text: value}}, lines[index+1:blockEnd(lines, index, column)]...)
		for _, scriptLine := range script {
			if strings.Contains(scriptLine.text, "${{") {
				violations = append(violations, fmt.Sprintf("line %d: a run: script holds an expression, %q; it reaches the shell through env:", scriptLine.number, scriptLine.text))
			}
		}
	}
	if scripts == 0 {
		violations = append(violations, "the workflow has no run: key, so this rule read nothing")
	}
	return violations
}

var pinnedActionPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(/[A-Za-z0-9_./-]+)?@[0-9a-f]{40}$`)

var tagCommentPattern = regexp.MustCompile(`^v[0-9]+(\.[0-9]+)*$`)

// pinnedActionViolations holds every action to owner/repository@<40 hex> with its tag in a trailing comment. A tag or
// a branch can be moved to other code under a release that holds signing and write permissions; a commit can't, and
// the comment says which release the commit is.
func pinnedActionViolations(lines []workflowLine) []string {
	var violations []string
	actions := 0
	for _, line := range lines {
		key, value, _, ok := mappingKey(line)
		if !ok || key != "uses" {
			continue
		}
		actions++
		reference, comment, _ := strings.Cut(value, "#")
		if reference = strings.TrimSpace(reference); !pinnedActionPattern.MatchString(reference) {
			violations = append(violations, fmt.Sprintf("line %d: uses %q, where every action is owner/repository@<40 hex>", line.number, reference))
		}
		if comment = strings.TrimSpace(comment); !tagCommentPattern.MatchString(comment) {
			violations = append(violations, fmt.Sprintf("line %d: uses %q with %q for its trailing comment, where it names the tag the commit is", line.number, reference, comment))
		}
	}
	if actions == 0 {
		violations = append(violations, "the workflow has no uses: key, so this rule read nothing")
	}
	return violations
}

var latestFlagPattern = regexp.MustCompile(`--latest[^\s"';|&)]*`)

// latestGuard is the comparison that alone lets a release take latest: none, or the latest's block lower than this
// one, so an older block finishing late never takes latest back.
const latestGuard = `"$latestBlock" -lt "$BLOCK"`

// controlLine is whether a script line opens, divides or closes an if.
func controlLine(text string) bool {
	for _, word := range []string{"if", "elif", "else", "fi"} {
		if text == word || strings.HasPrefix(text, word+" ") || strings.HasPrefix(text, word+";") {
			return true
		}
	}
	return false
}

// latestViolations holds that latest is set in one place: one `--latest` that isn't `--latest=false`, in publish,
// directly under the if that compares blocks. Publishing says --latest=false, since GitHub makes a newly published
// release latest unless told otherwise, and make_latest, the API's spelling, appears nowhere.
func latestViolations(lines []workflowLine) []string {
	var violations []string
	ranges := jobRanges(lines)
	var setters []int
	publishes := 0
	for index, line := range lines {
		if strings.Contains(line.text, "make_latest") {
			violations = append(violations, fmt.Sprintf("line %d: make_latest, where latest is set only by publish's guarded --latest: %q", line.number, line.text))
		}
		if strings.Contains(line.text, "--draft=false") {
			if !strings.Contains(line.text, "--latest=false") {
				violations = append(violations, fmt.Sprintf("line %d: a release is published without --latest=false, so GitHub makes it latest: %q", line.number, line.text))
			}
			if jobOf(ranges, index) == "publish" {
				publishes++
			}
		}
		for _, flag := range latestFlagPattern.FindAllString(line.text, -1) {
			if flag != "--latest=false" {
				setters = append(setters, index)
			}
		}
	}
	if publishes == 0 {
		violations = append(violations, "the publish job has no --draft=false, so this rule can't see it publish with --latest=false")
	}
	if len(setters) != 1 {
		var numbers []int
		for _, index := range setters {
			numbers = append(numbers, lines[index].number)
		}
		return append(violations, fmt.Sprintf("latest is set on the lines %v, and in exactly one place, publish's, behind the block comparison", numbers))
	}
	setter := setters[0]
	if job := jobOf(ranges, setter); job != "publish" {
		violations = append(violations, fmt.Sprintf("line %d: latest is set in the job %q, and only publish sets it", lines[setter].number, job))
	}
	guard := "nothing"
	for index := setter - 1; index >= 0; index-- {
		if controlLine(lines[index].text) {
			guard = lines[index].text
			break
		}
	}
	if !strings.HasPrefix(guard, "if ") || !strings.Contains(guard, latestGuard) {
		violations = append(violations, fmt.Sprintf("line %d: latest is set under %q, and only directly under an if holding %s", lines[setter].number, guard, latestGuard))
	}
	return violations
}

// publishNeedsViolations holds that publish needs draft and clean-machine, so nothing is public before the draft
// holds the four files and every clean machine has installed them.
func publishNeedsViolations(lines []workflowLine) []string {
	var violations []string
	ranges := jobRanges(lines)
	if !slices.ContainsFunc(ranges, func(job jobRange) bool { return job.name == "draft" }) {
		violations = append(violations, "the workflow has no draft job")
	}
	for _, job := range ranges {
		if job.name != "publish" {
			continue
		}
		needs := jobNeeds(lines, job)
		for _, wanted := range []string{"draft", "clean-machine"} {
			if !slices.Contains(needs, wanted) {
				violations = append(violations, fmt.Sprintf("line %d: publish needs %v, and needs %s", lines[job.start].number, needs, wanted))
			}
		}
		return violations
	}
	return append(violations, "the workflow has no publish job")
}

// firstStructuralIndent is the indentation of a block's first structural line, the column its own keys are at, or -1
// for a block that holds none.
func firstStructuralIndent(block []workflowLine) int {
	for _, line := range block {
		if line.structural() {
			return line.indent
		}
	}
	return -1
}

// dispatchInput is the fields of the workflow_dispatch input named name, each value without its comment, or nil when
// there is no such input.
func dispatchInput(lines []workflowLine, name string) map[string]string {
	for _, trigger := range topLevel(lines, "on") {
		start, end := trigger, blockEnd(lines, trigger, 0)
		for _, wanted := range []string{"workflow_dispatch", "inputs", name} {
			column := firstStructuralIndent(lines[start+1 : end])
			found := false
			for at := start + 1; at < end; at++ {
				if key, _, _, ok := mappingKey(lines[at]); ok && lines[at].indent == column && key == wanted {
					start, end, found = at, blockEnd(lines, at, column), true
					break
				}
			}
			if !found {
				return nil
			}
		}
		fields := map[string]string{}
		column := firstStructuralIndent(lines[start+1 : end])
		for _, line := range lines[start+1 : end] {
			if key, value, _, ok := mappingKey(line); ok && line.indent == column {
				fields[key] = strings.TrimSpace(withoutComment(value))
			}
		}
		return fields
	}
	return nil
}

// jobValues is every value of the job-level key name in job, each without its comment.
func jobValues(lines []workflowLine, job jobRange, name string) []string {
	column := firstStructuralIndent(lines[job.start+1 : job.end])
	var values []string
	for _, line := range lines[job.start+1 : job.end] {
		if key, value, _, ok := mappingKey(line); ok && line.indent == column && key == name {
			values = append(values, strings.TrimSpace(withoutComment(value)))
		}
	}
	return values
}

// publishOnlyWhenAskedViolations holds Kirk's word that nothing is public until the dispatcher says so: the publish
// input is a boolean that defaults to false, and the publish job runs only under `if: inputs.publish`, so a dispatch
// that says nothing of publishing ends at a proven draft.
func publishOnlyWhenAskedViolations(lines []workflowLine) []string {
	var violations []string
	input := dispatchInput(lines, "publish")
	if input == nil {
		violations = append(violations, "workflow_dispatch has no publish input")
	} else {
		if input["type"] != "boolean" {
			violations = append(violations, fmt.Sprintf("the publish input's type is %q, and is boolean", input["type"]))
		}
		if input["default"] != "false" {
			violations = append(violations, fmt.Sprintf("the publish input's default is %q, and is false", input["default"]))
		}
	}
	for _, job := range jobRanges(lines) {
		if job.name != "publish" {
			continue
		}
		conditions := jobValues(lines, job, "if")
		if len(conditions) != 1 || (conditions[0] != "inputs.publish" && conditions[0] != "${{ inputs.publish }}") {
			violations = append(violations, fmt.Sprintf("line %d: publish runs under the conditions %q, and only under if: inputs.publish", lines[job.start].number, conditions))
		}
		return violations
	}
	return append(violations, "the workflow has no publish job")
}

// workflowRule is one safety rule, by the name its mutants refer to it by.
type workflowRule struct {
	name  string
	check func([]workflowLine) []string
}

var workflowRules = []workflowRule{
	{name: "OnlyDispatch", check: onlyDispatchViolations},
	{name: "TopLevelPermissionsEmpty", check: topLevelPermissionsViolations},
	{name: "NoExpressionInRun", check: runInterpolationViolations},
	{name: "ActionsPinnedBySha", check: pinnedActionViolations},
	{name: "LatestBehindBlockComparison", check: latestViolations},
	{name: "PublishNeedsDraft", check: publishNeedsViolations},
	{name: "PublishOnlyWhenAsked", check: publishOnlyWhenAskedViolations},
}

// workflowMutant is one edit of the real workflow that loosens what its rule holds: from, which appears in the
// workflow exactly once, becomes to.
type workflowMutant struct {
	name string
	rule string
	from string
	to   string
}

var workflowMutants = []workflowMutant{
	// OnlyDispatch.
	{
		name: "a push to main triggers it beside the button",
		rule: "OnlyDispatch",
		from: "\non:\n    workflow_dispatch:\n",
		to:   "\non:\n    push:\n        branches: [main]\n    workflow_dispatch:\n",
	},
	{
		name: "pull_request_target is added after the inputs",
		rule: "OnlyDispatch",
		from: "                default: false\n\n# No job gets",
		to:   "                default: false\n    pull_request_target:\n\n# No job gets",
	},
	{
		name: "a second on, quoted, triggers on push",
		rule: "OnlyDispatch",
		from: "\npermissions: {}\n",
		to:   "\n\"on\": [push]\npermissions: {}\n",
	},

	// TopLevelPermissionsEmpty.
	{
		name: "the top-level permissions are write-all",
		rule: "TopLevelPermissionsEmpty",
		from: "\npermissions: {}\n",
		to:   "\npermissions: write-all\n",
	},
	{
		name: "the top-level permissions grant contents write",
		rule: "TopLevelPermissionsEmpty",
		from: "\npermissions: {}\n",
		to:   "\npermissions:\n    contents: write\n",
	},
	{
		name: "the top-level permissions are gone, so the repository default reaches every job",
		rule: "TopLevelPermissionsEmpty",
		from: "\npermissions: {}\n",
		to:   "\n",
	},

	// NoExpressionInRun.
	{
		name: "the notes are pasted into the draft script",
		rule: "NoExpressionInRun",
		from: `printf '%s\n' "$NOTES" > "$notes"`,
		to:   `printf '%s\n' '${{ inputs.notes }}' > "$notes"`,
	},
	{
		name: "the target commit is read from github.event",
		rule: "NoExpressionInRun",
		from: `--target "$COMMIT"`,
		to:   `--target "${{ github.event.inputs.commit }}"`,
	},
	{
		name: "plan's version output is pasted into an inline run",
		rule: "NoExpressionInRun",
		from: `run: sh cloud/release/build.sh "$VERSION" "$COMMIT" dist`,
		to:   `run: sh cloud/release/build.sh "${{ needs.plan.outputs.version }}" "$COMMIT" dist`,
	},
	{
		name: "the block is pasted into a shell comment, which GitHub expands all the same",
		rule: "NoExpressionInRun",
		from: "# A block is a number, and a leading zero",
		to:   "# A block, ${{ inputs.block }}, is a number, and a leading zero",
	},

	// ActionsPinnedBySha.
	{
		name: "setup-go is pinned by its tag",
		rule: "ActionsPinnedBySha",
		from: "actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0",
		to:   "actions/setup-go@v7.1.0",
	},
	{
		name: "attest is pinned by a short sha",
		rule: "ActionsPinnedBySha",
		from: "actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6 # v4.2.2",
		to:   "actions/attest@1e69f48 # v4.2.2",
	},
	{
		name: "upload-artifact follows a branch",
		rule: "ActionsPinnedBySha",
		from: "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2",
		to:   "actions/upload-artifact@main # v7.0.2",
	},
	{
		name: "upload-artifact's sha names no tag",
		rule: "ActionsPinnedBySha",
		from: "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2",
		to:   "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9",
	},
	{
		name: "a third-party release action by its tag drafts the release",
		rule: "ActionsPinnedBySha",
		from: "            - name: Draft the release with its four files\n",
		to:   "            - uses: softprops/action-gh-release@v2\n            - name: Draft the release with its four files\n",
	},

	// LatestBehindBlockComparison.
	{
		name: "the block comparison is gone",
		rule: "LatestBehindBlockComparison",
		from: `if [ -z "$latestBlock" ] || [ "$latestBlock" -lt "$BLOCK" ]; then`,
		to:   "if true; then",
	},
	{
		name: "the comparison is flipped, so an older block takes latest back",
		rule: "LatestBehindBlockComparison",
		from: `-lt "$BLOCK"`,
		to:   `-gt "$BLOCK"`,
	},
	{
		name: "the comparison lets an equal block take latest",
		rule: "LatestBehindBlockComparison",
		from: `-lt "$BLOCK"`,
		to:   `-le "$BLOCK"`,
	},
	{
		name: "latest is set after the comparison's fi",
		rule: "LatestBehindBlockComparison",
		from: "                      gh release edit \"v$VERSION\" --repo \"$GITHUB_REPOSITORY\" --latest\n                  else\n                      echo \"latest stays $latest: its block $latestBlock is not lower than $BLOCK\"\n                  fi\n",
		to:   "                  else\n                      echo \"latest stays $latest: its block $latestBlock is not lower than $BLOCK\"\n                  fi\n                  gh release edit \"v$VERSION\" --repo \"$GITHUB_REPOSITORY\" --latest\n",
	},
	{
		name: "latest is set in the comparison's else",
		rule: "LatestBehindBlockComparison",
		from: "                      gh release edit \"v$VERSION\" --repo \"$GITHUB_REPOSITORY\" --latest\n                  else\n",
		to:   "                      echo \"becoming latest\"\n                  else\n                      gh release edit \"v$VERSION\" --repo \"$GITHUB_REPOSITORY\" --latest\n",
	},
	{
		name: "publishing makes the release latest at once",
		rule: "LatestBehindBlockComparison",
		from: "--draft=false --latest=false",
		to:   "--draft=false --latest",
	},
	{
		name: "publishing says nothing of latest, so GitHub makes it latest",
		rule: "LatestBehindBlockComparison",
		from: "--draft=false --latest=false",
		to:   "--draft=false",
	},
	{
		name: "the draft is created as latest",
		rule: "LatestBehindBlockComparison",
		from: "--draft \\\n",
		to:   "--draft \\\n                      --latest=true \\\n",
	},
	{
		name: "publish sets make_latest through the API",
		rule: "LatestBehindBlockComparison",
		from: `run: gh release edit "v$VERSION" --repo "$GITHUB_REPOSITORY" --draft=false --latest=false`,
		to:   `run: gh api -X PATCH "repos/$GITHUB_REPOSITORY/releases/v$VERSION" -F draft=false -f make_latest=true`,
	},

	// PublishNeedsDraft.
	{
		name: "publish no longer needs draft",
		rule: "PublishNeedsDraft",
		from: "needs: [plan, draft, clean-machine]\n        if: inputs.publish",
		to:   "needs: [plan, clean-machine]\n        if: inputs.publish",
	},
	{
		name: "publish no longer needs the clean machines",
		rule: "PublishNeedsDraft",
		from: "needs: [plan, draft, clean-machine]\n        if: inputs.publish",
		to:   "needs: [plan, draft]\n        if: inputs.publish",
	},
	{
		name: "publish's needs are a block list without draft",
		rule: "PublishNeedsDraft",
		from: "needs: [plan, draft, clean-machine]\n        if: inputs.publish",
		to:   "needs:\n            - plan\n            - clean-machine\n        if: inputs.publish",
	},

	// PublishOnlyWhenAsked.
	{
		name: "the publish job's if is dropped, so every proven draft is published",
		rule: "PublishOnlyWhenAsked",
		from: "        if: inputs.publish\n",
		to:   "",
	},
	{
		name: "the publish input defaults to true, so a dispatch that says nothing publishes",
		rule: "PublishOnlyWhenAsked",
		from: "                default: false\n",
		to:   "                default: true\n",
	},
	{
		name: "the publish job runs always, whatever the input says",
		rule: "PublishOnlyWhenAsked",
		from: "        if: inputs.publish\n",
		to:   "        if: always()\n",
	},
}

func readWorkflow(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ruleNamed(t *testing.T, name string) func([]workflowLine) []string {
	t.Helper()
	for _, rule := range workflowRules {
		if rule.name == name {
			return rule.check
		}
	}
	t.Fatalf("no rule is named %s", name)
	return nil
}

func TestReleaseWorkflowHoldsItsSafetyRules(t *testing.T) {
	t.Parallel()
	lines := readLines(readWorkflow(t))
	for _, rule := range workflowRules {
		for _, violation := range rule.check(lines) {
			t.Errorf("%s: %s", rule.name, violation)
		}
	}
}

func TestReleaseWorkflowRulesRefuseTheirMutants(t *testing.T) {
	t.Parallel()
	source := readWorkflow(t)
	refuses := map[string]int{}
	for _, mutant := range workflowMutants {
		refuses[mutant.rule]++
	}
	for _, rule := range workflowRules {
		if refuses[rule.name] == 0 {
			t.Errorf("%s has no mutant, so it hasn't been shown to refuse anything", rule.name)
		}
	}
	for _, mutant := range workflowMutants {
		t.Run(mutant.name, func(t *testing.T) {
			t.Parallel()
			if count := strings.Count(source, mutant.from); count != 1 {
				t.Fatalf("the mutant's text appears %d times in release.yml, and must appear once; move the mutant to the workflow's text:\n%s", count, mutant.from)
			}
			check := ruleNamed(t, mutant.rule)
			violations := check(readLines(strings.Replace(source, mutant.from, mutant.to, 1)))
			if len(violations) == 0 {
				t.Fatalf("%s passed the mutant, which it exists to refuse", mutant.rule)
			}
			t.Logf("%s refused it: %s", mutant.rule, strings.Join(violations, "; "))
		})
	}
}
