package main

// The release workflows' rules (#ysw65t2, the release contract), held here so a later edit of
// .github/workflows/release.yml or release-retry.yml can't loosen one without a test failing.
//
// The module has no YAML library, so the rules read a workflow line by line, by indentation, which is how YAML nests:
// a key's block is every line after it indented deeper. The workflows are written in the plain block style these rules
// read, and a rule that meets another style fails rather than guessing.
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
	"strconv"
	"strings"
	"testing"
)

// releaseWorkflowPath is the release workflow, from this package's directory, where go test runs.
var releaseWorkflowPath = filepath.Join("..", "..", "..", ".github", "workflows", "release.yml")

// releaseRetryWorkflowPath is the workflow that runs a failed release's failed jobs again.
var releaseRetryWorkflowPath = filepath.Join("..", "..", "..", ".github", "workflows", "release-retry.yml")

// workflowLine is one line of a workflow: its number from 1, its indentation in spaces, and its text after them.
type workflowLine struct {
	number int
	indent int
	text   string
}

// readWorkflowLines splits a workflow into its lines.
func readWorkflowLines(source string) []workflowLine {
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

// mappingKeyPattern is a line's `key: value` or `- key: value`.
var mappingKeyPattern = regexp.MustCompile(`^(- )?([A-Za-z0-9_.'"-]+):(?:[ \t]+(.*))?$`)

// mappingKey reads a line as `key: value` or `- key: value`: the key with its quotes taken off, so a quoted "on" is
// still on, the value as written, and the column the key starts at.
func mappingKey(line workflowLine) (string, string, int, bool) {
	match := mappingKeyPattern.FindStringSubmatch(line.text)
	if match == nil {
		return "", "", 0, false
	}
	return strings.Trim(match[2], `"'`), match[3], line.indent + len(match[1]), true
}

// withoutComment is a value without a trailing `# ...` comment.
func withoutComment(value string) string {
	before, _, _ := strings.Cut(value, " #")
	return strings.TrimSpace(before)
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
		key, _, _, isKey := mappingKey(line)
		if !isKey {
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
		if key, _, _, isKey := mappingKey(line); isKey && line.indent == 0 && key == name {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// workflowJob is one job under jobs:, from its name's line to just past its block.
type workflowJob struct {
	name  string
	start int
	end   int
}

// workflowJobs are the jobs under every top-level jobs:.
func workflowJobs(lines []workflowLine) []workflowJob {
	var jobs []workflowJob
	for _, at := range topLevel(lines, "jobs") {
		end := blockEnd(lines, at, 0)
		column := firstStructuralIndent(lines[at+1 : end])
		for index := at + 1; index < end; index++ {
			name, _, _, isKey := mappingKey(lines[index])
			if isKey && lines[index].indent == column {
				jobs = append(jobs, workflowJob{name: name, start: index, end: blockEnd(lines, index, column)})
			}
		}
	}
	return jobs
}

// jobNamed is the job named name, or false when there is none.
func jobNamed(lines []workflowLine, name string) (workflowJob, bool) {
	for _, job := range workflowJobs(lines) {
		if job.name == name {
			return job, true
		}
	}
	return workflowJob{}, false
}

// jobOf names the job holding lines[index], or "" outside every job.
func jobOf(jobs []workflowJob, index int) string {
	for _, job := range jobs {
		if index >= job.start && index < job.end {
			return job.name
		}
	}
	return ""
}

// jobValues is every value of the job-level key name in job, each without its comment.
func jobValues(lines []workflowLine, job workflowJob, name string) []string {
	column := firstStructuralIndent(lines[job.start+1 : job.end])
	var values []string
	for _, line := range lines[job.start+1 : job.end] {
		if key, value, _, isKey := mappingKey(line); isKey && line.indent == column && key == name {
			values = append(values, withoutComment(value))
		}
	}
	return values
}

// jobNeeds is a job's needs, written inline (`needs: [plan, page]` or `needs: plan`) or as a block of `- name` items.
func jobNeeds(lines []workflowLine, job workflowJob) []string {
	column := firstStructuralIndent(lines[job.start+1 : job.end])
	for at := job.start + 1; at < job.end; at++ {
		key, value, _, isKey := mappingKey(lines[at])
		if !isKey || lines[at].indent != column || key != "needs" {
			continue
		}
		var names []string
		value = withoutComment(value)
		if value == "" {
			for _, item := range lines[at+1 : blockEnd(lines, at, column)] {
				if item.structural() && strings.HasPrefix(item.text, "- ") {
					names = append(names, strings.TrimSpace(strings.TrimPrefix(item.text, "- ")))
				}
			}
			return names
		}
		for name := range strings.SplitSeq(strings.Trim(value, "[]"), ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		return names
	}
	return nil
}

// onMergeToMainViolations holds that the one trigger is a push to main: never a pull request, whose code would run
// with the release's permissions, and never a button, since main is the only road to a release.
func onMergeToMainViolations(lines []workflowLine) []string {
	var violations []string
	triggers := topLevel(lines, "on")
	if len(triggers) != 1 {
		violations = append(violations, fmt.Sprintf("the workflow has %d top-level on: keys, and holds one",
			len(triggers)))
	}
	for _, index := range triggers {
		end := blockEnd(lines, index, 0)
		if names := childKeys(lines[index+1 : end]); !slices.Equal(names, []string{"push"}) {
			violations = append(violations, fmt.Sprintf("line %d: on: names %v, and push is the only trigger",
				lines[index].number, names))
		}
		var branches []string
		for _, line := range lines[index+1 : end] {
			if key, value, _, isKey := mappingKey(line); isKey && key == "branches" {
				branches = append(branches, withoutComment(value))
			}
		}
		if !slices.Equal(branches, []string{"[main]"}) {
			violations = append(violations, fmt.Sprintf("line %d: the push names the branches %v, and main alone",
				lines[index].number, branches))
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
		violations = append(violations, fmt.Sprintf(
			"the workflow has %d top-level permissions keys, and holds exactly one, {}", len(permissions)))
	}
	for _, index := range permissions {
		_, value, _, _ := mappingKey(lines[index])
		if value = withoutComment(value); value != "{}" {
			violations = append(violations, fmt.Sprintf("line %d: the top-level permissions are %q, and are {}",
				lines[index].number, value))
		}
		if scopes := childKeys(lines[index+1 : blockEnd(lines, index, 0)]); len(scopes) != 0 {
			violations = append(violations, fmt.Sprintf(
				"line %d: the top-level permissions grant %v, and grant nothing", lines[index].number, scopes))
		}
	}
	return violations
}

// everyJobNamesItsPermissionsViolations holds that each job names its own permissions, so what a job may do is said
// beside it rather than left to the top's empty set by accident.
func everyJobNamesItsPermissionsViolations(lines []workflowLine) []string {
	var violations []string
	jobs := workflowJobs(lines)
	if len(jobs) == 0 {
		return []string{"the workflow has no job, so this rule read nothing"}
	}
	for _, job := range jobs {
		if len(jobValues(lines, job, "permissions")) != 1 {
			violations = append(violations, fmt.Sprintf("line %d: the job %s names no permissions of its own",
				lines[job.start].number, job.name))
		}
	}
	return violations
}

// noExpressionInRunViolations holds that no run: script holds an expression. GitHub pastes an expression's value into
// the script before the shell reads it, so an output or an event's field there runs as shell. Values reach the shell
// through env: instead. The rule is every `${{`, since an output carries any text as readily.
func noExpressionInRunViolations(lines []workflowLine) []string {
	var violations []string
	scripts := 0
	for index, line := range lines {
		key, value, column, isKey := mappingKey(line)
		if !isKey || key != "run" {
			continue
		}
		scripts++
		script := append([]workflowLine{{number: line.number, text: value}},
			lines[index+1:blockEnd(lines, index, column)]...)
		for _, scriptLine := range script {
			if strings.Contains(scriptLine.text, "${{") {
				violations = append(violations, fmt.Sprintf(
					"line %d: a run: script holds an expression, %q; it reaches the shell through env:",
					scriptLine.number, scriptLine.text))
			}
		}
	}
	if scripts == 0 {
		violations = append(violations, "the workflow has no run: key, so this rule read nothing")
	}
	return violations
}

// pinnedActionPattern is an action pinned by its commit: owner/repository, an optional path, and 40 hex.
var pinnedActionPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(/[A-Za-z0-9_./-]+)?@[0-9a-f]{40}$`)

// tagCommentPattern is the tag a pinned commit is, in its trailing comment.
var tagCommentPattern = regexp.MustCompile(`^v[0-9]+(\.[0-9]+)*$`)

// pinnedActionViolations holds every action to owner/repository@<40 hex> with its tag in a trailing comment. A tag or
// a branch can be moved to other code under a release that holds publishing and write permissions; a commit can't,
// and the comment says which release the commit is.
func pinnedActionViolations(lines []workflowLine) []string {
	var violations []string
	actions := 0
	for _, line := range lines {
		key, value, _, isKey := mappingKey(line)
		if !isKey || key != "uses" {
			continue
		}
		actions++
		reference, comment, _ := strings.Cut(value, "#")
		if reference = strings.TrimSpace(reference); !pinnedActionPattern.MatchString(reference) {
			violations = append(violations, fmt.Sprintf(
				"line %d: uses %q, where every action is owner/repository@<40 hex>", line.number, reference))
		}
		if comment = strings.TrimSpace(comment); !tagCommentPattern.MatchString(comment) {
			violations = append(violations, fmt.Sprintf(
				"line %d: uses %q with %q for its trailing comment, where it names the tag the commit is",
				line.number, reference, comment))
		}
	}
	if actions == 0 {
		violations = append(violations, "the workflow has no uses: key, so this rule read nothing")
	}
	return violations
}

// oneReleaseAtATimeViolations holds one concurrency group for the whole workflow that never cancels a run in progress,
// since a release cancelled between its page and npm leaves a page whose packages never published.
func oneReleaseAtATimeViolations(lines []workflowLine) []string {
	var violations []string
	groups := topLevel(lines, "concurrency")
	if len(groups) != 1 {
		return []string{fmt.Sprintf("the workflow has %d top-level concurrency keys, and holds one", len(groups))}
	}
	cancels := 0
	for _, line := range lines {
		key, value, _, isKey := mappingKey(line)
		if !isKey || key != "cancel-in-progress" {
			continue
		}
		cancels++
		if withoutComment(value) != "false" {
			violations = append(violations, fmt.Sprintf("line %d: cancel-in-progress is %q, and a release is never "+
				"cancelled", line.number, withoutComment(value)))
		}
	}
	if cancels != 1 {
		violations = append(violations, fmt.Sprintf("cancel-in-progress is said %d times, and once, at the top",
			cancels))
	}
	return violations
}

// switchedViolations holds Kirk's switch: the plan reads the repository variable RELEASE_ON_MERGE, says it is off and
// plans nothing unless it is true, and the build runs only on a plan that says release.
func switchedViolations(lines []workflowLine) []string {
	var violations []string
	plan, found := jobNamed(lines, "plan")
	if !found {
		return []string{"the workflow has no plan job"}
	}
	planText := ""
	for _, line := range lines[plan.start:plan.end] {
		planText += line.text + "\n"
	}
	for _, wanted := range []string{
		"RELEASE_ON_MERGE: ${{ vars.RELEASE_ON_MERGE }}",
		`if [ "$RELEASE_ON_MERGE" != "true" ]; then`,
		`echo "on=false" >> "$GITHUB_OUTPUT"`,
		"if: steps.switch.outputs.on == 'true'",
	} {
		if !strings.Contains(planText, wanted) {
			violations = append(violations, fmt.Sprintf("the plan job doesn't hold %q", wanted))
		}
	}
	build, found := jobNamed(lines, "build")
	if !found {
		return append(violations, "the workflow has no build job")
	}
	if conditions := jobValues(lines, build, "if"); !slices.Equal(conditions,
		[]string{"needs.plan.outputs.release == 'true'"}) {
		violations = append(violations, fmt.Sprintf("line %d: build runs under %q, and only on a plan that releases",
			lines[build.start].number, conditions))
	}
	return violations
}

// buildFromItsSubmodulesViolations holds the release contract's clean checkout: the build job checks out its
// submodules recursively, proves every module go.work uses is there before anything builds, so a checkout without
// them fails by name rather than building something else, and builds with build.sh alone, which refuses any go but
// go.mod's toolchain.
func buildFromItsSubmodulesViolations(lines []workflowLine) []string {
	var violations []string
	build, found := jobNamed(lines, "build")
	if !found {
		return []string{"the workflow has no build job"}
	}
	recursive := 0
	proves := false
	builds := 0
	for _, line := range lines[build.start:build.end] {
		key, value, _, isKey := mappingKey(line)
		switch {
		case isKey && key == "submodules" && withoutComment(value) == "recursive":
			recursive++
		case isKey && key == "name" && withoutComment(value) == "Prove the checkout holds every module go.work uses":
			proves = true
		case isKey && key == "run" && strings.Contains(value, "go/release/build.sh"):
			builds++
			if !strings.Contains(line.text, `sh go/release/build.sh "$VERSION" "$GITHUB_SHA" dist/binaries`) ||
				strings.Contains(line.text, " -") {
				violations = append(violations, fmt.Sprintf("line %d: build.sh runs as %q, and with its three "+
					"arguments alone", line.number, line.text))
			}
		}
	}
	if recursive != 1 {
		violations = append(violations, "the build job's checkout doesn't take its submodules recursively")
	}
	if !proves {
		violations = append(violations, "the build job doesn't prove every module go.work uses is checked out")
	}
	if builds != 1 {
		violations = append(violations, fmt.Sprintf("the build job runs build.sh %d times, and once", builds))
	}
	return violations
}

// npmPublishPattern is a script running npm publish itself.
var npmPublishPattern = regexp.MustCompile(`(^|[^\w-])npm publish(\s|$)`)

// releaseOrderViolations holds the release contract's order: the page needs the packages and every clean machine,
// npm needs the page and runs in the npm environment alone, which deploys from main and which trusted publishing names,
// and the consumer installs need npm.
func releaseOrderViolations(lines []workflowLine) []string {
	var violations []string
	for job, wanted := range map[string][]string{
		"page":     {"package", "clean-machine"},
		"npm":      {"page"},
		"consumer": {"npm"},
	} {
		found, ok := jobNamed(lines, job)
		if !ok {
			violations = append(violations, "the workflow has no "+job+" job")
			continue
		}
		needs := jobNeeds(lines, found)
		for _, need := range wanted {
			if !slices.Contains(needs, need) {
				violations = append(violations, fmt.Sprintf("line %d: %s needs %v, and needs %s",
					lines[found.start].number, job, needs, need))
			}
		}
	}
	for _, job := range workflowJobs(lines) {
		environments := jobValues(lines, job, "environment")
		switch {
		case job.name == "npm" && !slices.Equal(environments, []string{"npm"}):
			violations = append(violations, fmt.Sprintf("line %d: npm runs in the environments %v, and in npm alone",
				lines[job.start].number, environments))
		case job.name != "npm" && len(environments) != 0:
			violations = append(violations, fmt.Sprintf("line %d: %s runs in the environments %v, and only npm "+
				"publishes", lines[job.start].number, job.name, environments))
		}
	}
	for _, line := range lines {
		if line.structural() && npmPublishPattern.MatchString(line.text) {
			violations = append(violations, fmt.Sprintf("line %d: a job runs npm publish itself, where the npm "+
				"job's steward release publishes, in order", line.number))
		}
	}
	return violations
}

// latestFlagPattern is a --latest flag as gh spells it, with or without a value.
var latestFlagPattern = regexp.MustCompile(`--latest[^\s"';|&)]*`)

// latestGuard is the comparison that alone lets a release take latest: none, or the latest's number lower than this
// one's, so a late older run never takes latest back.
const latestGuard = `"$latestNumber" -lt "$number"`

// controlLine is whether a script line opens, divides or closes an if.
func controlLine(text string) bool {
	for _, word := range []string{"if", "elif", "else", "fi"} {
		if text == word || strings.HasPrefix(text, word+" ") || strings.HasPrefix(text, word+";") {
			return true
		}
	}
	return false
}

// latestBehindTheComparisonViolations holds that latest is set in one place: one `--latest` that isn't
// `--latest=false`, in the page job, directly under the if that compares numbers. Publishing the draft says
// --latest=false, since GitHub makes a newly published release latest unless told otherwise, and make_latest, the
// API's spelling, appears nowhere.
func latestBehindTheComparisonViolations(lines []workflowLine) []string {
	var violations []string
	jobs := workflowJobs(lines)
	var setters []int
	publishes := 0
	for index, line := range lines {
		if strings.Contains(line.text, "make_latest") {
			violations = append(violations, fmt.Sprintf("line %d: make_latest, where latest is set only by the "+
				"page's guarded --latest: %q", line.number, line.text))
		}
		if strings.Contains(line.text, "--draft=false") {
			if !strings.Contains(line.text, "--latest=false") {
				violations = append(violations, fmt.Sprintf("line %d: a release is published without "+
					"--latest=false, so GitHub makes it latest: %q", line.number, line.text))
			}
			if jobOf(jobs, index) == "page" {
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
		violations = append(violations, "the page job has no --draft=false, so this rule can't see it publish with "+
			"--latest=false")
	}
	if len(setters) != 1 {
		var numbers []int
		for _, index := range setters {
			numbers = append(numbers, lines[index].number)
		}
		return append(violations, fmt.Sprintf("latest is set on the lines %v, and in exactly one place, the page's, "+
			"behind the number comparison", numbers))
	}
	setter := setters[0]
	if job := jobOf(jobs, setter); job != "page" {
		violations = append(violations, fmt.Sprintf("line %d: latest is set in the job %q, and only the page sets it",
			lines[setter].number, job))
	}
	guard := "nothing"
	for index := setter - 1; index >= 0; index-- {
		if controlLine(lines[index].text) {
			guard = lines[index].text
			break
		}
	}
	if !strings.HasPrefix(guard, "if ") || !strings.Contains(guard, latestGuard) {
		violations = append(violations, fmt.Sprintf("line %d: latest is set under %q, and only directly under an if "+
			"holding %s", lines[setter].number, guard, latestGuard))
	}
	return violations
}

// latestReadFailsLoudlyViolations holds that the page reads the current latest without swallowing a failure: the gh
// call's error is kept, a 404 alone means no release is latest yet, and any other failure exits the step, so a moment
// of 5xx from GitHub never reads as no latest and hands latest to this release.
func latestReadFailsLoudlyViolations(lines []workflowLine) []string {
	page, found := jobNamed(lines, "page")
	if !found {
		return []string{"the workflow has no page job"}
	}
	var violations []string
	reads := 0
	notFound := false
	refused := false
	for index := page.start; index < page.end; index++ {
		text := lines[index].text
		if strings.Contains(text, "releases/latest") {
			reads++
			if strings.Contains(text, "|| true") || strings.Contains(text, "2> /dev/null") {
				violations = append(violations, fmt.Sprintf("line %d: the latest is read with its failure "+
					"swallowed: %q", lines[index].number, text))
			}
		}
		if strings.HasPrefix(text, `elif grep -q "HTTP 404"`) {
			notFound = true
		}
		if strings.Contains(text, "GitHub didn't say which release is latest") {
			following := index + 1
			for following < page.end && !lines[following].structural() {
				following++
			}
			refused = following < page.end && lines[following].text == "exit 1"
		}
	}
	if reads != 1 {
		violations = append(violations, fmt.Sprintf("the page reads the latest release %d times, and once", reads))
	}
	if !notFound {
		violations = append(violations, "the page doesn't read a 404 alone as no latest release")
	}
	if !refused {
		violations = append(violations, "the page doesn't fail when GitHub can't say which release is latest")
	}
	return violations
}

// npmRoundsLoop, npmRepublish and npmServedWait are the npm job's rounds: each publishes every package of a group
// unless npm holds it, then waits up to 10 minutes for npm to serve them all, three times before it gives up.
const (
	npmRoundsLoop = "for round in 1 2 3; do"
	npmRepublish  = `publish_unless_held "$name"`
	npmServedWait = `if "$steward" npm-served --version "$VERSION" --bound 10m ` +
		`--packages "$(IFS=,; printf '%s' "$*")"; then`
)

// npmPublishGroups are the npm job's groups in the order they publish: the platform packages, then the dispatcher,
// which depends on them, then the shim, which depends on the dispatcher.
var npmPublishGroups = []string{
	`publish_until_served "${platforms[@]}"`,
	`publish_until_served "$(package_name dist/npm/adamic)"`,
	`publish_until_served "$(package_name dist/npm/shim)"`,
}

// npmJobCeiling is the least the npm job's timeout-minutes may be: three groups, each up to three rounds of a 10-minute
// wait, and in every round each of the six packages' publishes pausing 45 s and 90 s between its attempts, rounded up
// to the minute, so the ceiling never cuts a round short.
const npmJobCeiling = 3*3*10 + (6*3*(45+90)+59)/60

// npmWaitsAndRepublishesViolations holds the npm job to Release's must (cohere's #1061): npm has answered a publish
// with success and never stored it, so inside the npm job every package is published again in each of three rounds
// unless npm holds it, each round ends in npm-served's 10-minute wait for npm to serve the group, and a group still
// unserved after the third fails the job by name; the groups publish platforms, dispatcher, shim, in that order; and
// the job's ceiling holds every round.
func npmWaitsAndRepublishesViolations(lines []workflowLine) []string {
	npm, found := jobNamed(lines, "npm")
	if !found {
		return []string{"the workflow has no npm job"}
	}
	var violations []string
	loops := 0
	var groups []string
	for index := npm.start; index < npm.end; index++ {
		text := lines[index].text
		if strings.HasPrefix(text, "publish_until_served ") {
			groups = append(groups, text)
		}
		if text != npmRoundsLoop {
			continue
		}
		loops++
		end := index + 1
		for end < npm.end && !(lines[end].indent == lines[index].indent && lines[end].text == "done") {
			end++
		}
		republish, wait := -1, -1
		for inside := index + 1; inside < end; inside++ {
			switch lines[inside].text {
			case npmRepublish:
				republish = inside
			case npmServedWait:
				wait = inside
			}
		}
		if republish < 0 {
			violations = append(violations, fmt.Sprintf("line %d: the rounds publish nothing, so a package npm "+
				"dropped is never published again; each round runs %s", lines[index].number, npmRepublish))
		}
		if wait < 0 {
			violations = append(violations, fmt.Sprintf("line %d: the rounds never wait for npm to serve what they "+
				"published; each round ends in %s", lines[index].number, npmServedWait))
		}
		if republish >= 0 && wait >= 0 && wait < republish {
			violations = append(violations, fmt.Sprintf("line %d: a round waits before it publishes",
				lines[wait].number))
		}
		after := end + 1
		for after < npm.end && !lines[after].structural() {
			after++
		}
		if after+1 >= npm.end || !strings.Contains(lines[after].text, "after three rounds") ||
			lines[after+1].text != "exit 1" {
			violations = append(violations, fmt.Sprintf("line %d: the job goes on after the third round, where it "+
				"fails naming what npm doesn't serve", lines[end].number))
		}
	}
	if loops != 1 {
		violations = append(violations, fmt.Sprintf("the npm job holds %q %d times, and once", npmRoundsLoop, loops))
	}
	if !slices.Equal(groups, npmPublishGroups) {
		violations = append(violations, fmt.Sprintf("the npm job publishes the groups %q, and %q in that order",
			groups, npmPublishGroups))
	}
	ceilings := jobValues(lines, npm, "timeout-minutes")
	if minutes, parseError := strconv.Atoi(strings.Join(ceilings, "")); len(ceilings) != 1 || parseError != nil ||
		minutes < npmJobCeiling {
		violations = append(violations, fmt.Sprintf("line %d: the npm job's timeout-minutes are %v, and at least %d, "+
			"so every round fits", lines[npm.start].number, ceilings, npmJobCeiling))
	}
	return violations
}

// workflowStep is one step of a job: its lines, from its `- ` line to just past its block, and its own keys with their
// values, each without its comment.
type workflowStep struct {
	start int
	end   int
	keys  map[string]string
}

// jobSteps are a job's steps in order, read from its steps: block.
func jobSteps(lines []workflowLine, job workflowJob) []workflowStep {
	column := firstStructuralIndent(lines[job.start+1 : job.end])
	var steps []workflowStep
	for at := job.start + 1; at < job.end; at++ {
		key, _, _, isKey := mappingKey(lines[at])
		if !isKey || lines[at].indent != column || key != "steps" {
			continue
		}
		end := blockEnd(lines, at, column)
		itemColumn := firstStructuralIndent(lines[at+1 : end])
		for index := at + 1; index < end; index++ {
			if lines[index].indent != itemColumn || !strings.HasPrefix(lines[index].text, "- ") {
				continue
			}
			step := workflowStep{start: index, end: blockEnd(lines, index, itemColumn), keys: map[string]string{}}
			for inside := index; inside < step.end; inside++ {
				if key, value, keyColumn, isKey := mappingKey(lines[inside]); isKey && keyColumn == itemColumn+2 {
					step.keys[key] = withoutComment(value)
				}
			}
			steps = append(steps, step)
		}
	}
	return steps
}

// stepWith is the text of a step's with: block, a line each, so two steps can be compared for what they hand their
// action.
func stepWith(lines []workflowLine, step workflowStep) string {
	text := ""
	inside := false
	for _, line := range lines[step.start:step.end] {
		if key, _, _, isKey := mappingKey(line); isKey && key == "with" {
			inside = true
			continue
		}
		if inside && line.structural() {
			text += line.text + "\n"
		}
	}
	return text
}

// loopBody is the lines inside the loop opened at lines[at], up to the `done` at its own indentation, within end.
func loopBody(lines []workflowLine, at int, end int) []workflowLine {
	stop := at + 1
	for stop < end && !(lines[stop].indent == lines[at].indent && lines[stop].text == "done") {
		stop++
	}
	return lines[at+1 : stop]
}

// The conditions the second and third attests run under: the first failed, then both did.
const (
	attestFirstFailed = "steps.attest-first.outcome != 'success'"
	attestBothFailed  = "steps.attest-first.outcome != 'success' && steps.attest-second.outcome != 'success'"
)

// npmPublishAttempts, npmPublishOnce and npmPublishPause are a package's publish attempts in the npm job: three, each
// the steward's npm stage for that one package, the second after 45 s and the third after 90 s more.
const (
	npmPublishAttempts = "for attempt in 1 2 3; do"
	npmPublishOnce     = `"$steward" release --version "$VERSION" --stage npm --publish "$name" || status=$?`
	npmPublishPause    = "sleep $((attempt * 45))"
)

// sigstoreWritesRetryViolations holds Release's must from cohere's #977: Sigstore's transparency log answers a write
// with a 500 now and then, and failed writes for an hour on Dec 11, so the package job attests in three steps, the
// first two continuing on error, the second after a 30 s wait and only when the first failed, the third after a 90 s
// wait and only when both failed, failing the job itself, all three attesting the same files; and in the npm job each
// package's publish, which writes provenance to the same log, has three attempts with a pause before each retry.
func sigstoreWritesRetryViolations(lines []workflowLine) []string {
	packageJob, found := jobNamed(lines, "package")
	if !found {
		return []string{"the workflow has no package job"}
	}
	var violations []string
	steps := jobSteps(lines, packageJob)
	var attests []int
	for index, step := range steps {
		if strings.HasPrefix(step.keys["uses"], "actions/attest@") {
			attests = append(attests, index)
		}
	}
	if len(attests) != 3 {
		violations = append(violations, fmt.Sprintf("the package job attests in %d steps, and in three, so a write "+
			"Sigstore refuses is tried again", len(attests)))
	} else {
		for attempt, want := range []struct {
			id        string
			condition string
			continues string
			pause     string
		}{
			{id: "attest-first", continues: "true"},
			{id: "attest-second", condition: attestFirstFailed, continues: "true", pause: "sleep 30"},
			{condition: attestBothFailed, pause: "sleep 90"},
		} {
			step := steps[attests[attempt]]
			if step.keys["id"] != want.id || step.keys["if"] != want.condition ||
				step.keys["continue-on-error"] != want.continues {
				violations = append(violations, fmt.Sprintf("line %d: attest %d has the id %q, runs if %q and "+
					"continues on error %q, and wants %q, %q and %q", lines[step.start].number, attempt+1,
					step.keys["id"], step.keys["if"], step.keys["continue-on-error"], want.id, want.condition,
					want.continues))
			}
			if want.pause == "" {
				continue
			}
			before := steps[attests[attempt]-1]
			if before.keys["run"] != want.pause || before.keys["if"] != want.condition {
				violations = append(violations, fmt.Sprintf("line %d: attest %d isn't after a step that runs %q if "+
					"%q", lines[step.start].number, attempt+1, want.pause, want.condition))
			}
			if stepWith(lines, step) != stepWith(lines, steps[attests[0]]) {
				violations = append(violations, fmt.Sprintf("line %d: attest %d attests other files than the "+
					"first", lines[step.start].number, attempt+1))
			}
		}
	}
	npm, found := jobNamed(lines, "npm")
	if !found {
		return append(violations, "the workflow has no npm job")
	}
	loops := 0
	for index := npm.start; index < npm.end; index++ {
		if lines[index].text != npmPublishAttempts {
			continue
		}
		loops++
		publishes, pauses := 0, 0
		for _, line := range loopBody(lines, index, npm.end) {
			switch line.text {
			case npmPublishOnce:
				publishes++
			case npmPublishPause:
				pauses++
			}
		}
		if publishes != 1 || pauses != 1 {
			violations = append(violations, fmt.Sprintf("line %d: a publish's attempts run the publish %d times and "+
				"pause %d times, and once each, as %s and %s", lines[index].number, publishes, pauses,
				npmPublishOnce, npmPublishPause))
		}
	}
	if loops != 1 {
		violations = append(violations, fmt.Sprintf("the npm job holds %q %d times, and once, so each publish has "+
			"three attempts", npmPublishAttempts, loops))
	}
	return violations
}

// The npm job's words when npm refuses a publish with `ENEEDAUTH`, cohere's from #na8nfxd: the trusted publisher every
// package's settings must name, the line naming the package, and the list of every package still to publish.
const (
	npmTrustedPublisher = `trusted_publisher="system-inc/adamic, release.yml, environment npm"`
	npmRefusedByTrust   = `if grep -q "^npm error code ENEEDAUTH$" "$npm_log"; then`
	npmNoPublisher      = `echo "npm holds no trusted publisher for $name matching $trusted_publisher. `
	npmStillToPublish   = `echo "still to publish at $VERSION: ${still_to_publish[*]}"`
	// npmLogged puts the stand-in that copies everything npm says into npm_log first on `PATH`, so the refusal is read
	// from npm's own words rather than from however steward reports the failure.
	npmLogged = `export PATH="$RUNNER_TEMP/npm-logged:$PATH"`
)

// eneedauthNamedViolations holds Release's must from cohere's #na8nfxd: under trusted publishing, npm's `ENEEDAUTH`
// means it holds no trusted publisher matching this run for the package, which npm words as a login problem, and a
// retry can't succeed. So inside a publish's attempts an `ENEEDAUTH` is read, from the log of everything npm said
// rather than steward's report of the failure, before any retry, says the package and the publisher it must name, lists
// every package still to publish, and ends the job.
func eneedauthNamedViolations(lines []workflowLine) []string {
	npm, found := jobNamed(lines, "npm")
	if !found {
		return []string{"the workflow has no npm job"}
	}
	var violations []string
	named := 0
	refusals := 0
	logged := 0
	for index := npm.start; index < npm.end; index++ {
		if lines[index].text == npmTrustedPublisher {
			named++
		}
		if lines[index].text == npmLogged {
			logged++
		}
		if lines[index].text != npmPublishAttempts {
			continue
		}
		body := loopBody(lines, index, npm.end)
		for at, line := range body {
			if line.text != npmRefusedByTrust {
				continue
			}
			refusals++
			says, lists, ends := false, false, false
			for _, inside := range body[at+1:] {
				if inside.indent == line.indent && inside.text == "fi" {
					break
				}
				says = says || strings.HasPrefix(inside.text, npmNoPublisher)
				lists = lists || inside.text == npmStillToPublish
				ends = ends || inside.text == "exit 1"
			}
			if !says || !lists || !ends {
				violations = append(violations, fmt.Sprintf("line %d: on ENEEDAUTH the publish names the trusted "+
					"publisher %v, lists what is still to publish %v and stops %v, and does all three",
					line.number, says, lists, ends))
			}
		}
	}
	if named != 1 {
		violations = append(violations, fmt.Sprintf("the npm job names the trusted publisher %d times, as %s, and "+
			"once", named, npmTrustedPublisher))
	}
	if logged != 1 {
		violations = append(violations, fmt.Sprintf("the npm job puts its npm logger on PATH %d times, as %s, and "+
			"once", logged, npmLogged))
	}
	if refusals != 1 {
		violations = append(violations, fmt.Sprintf("a publish's attempts read ENEEDAUTH %d times, as %s, and once",
			refusals, npmRefusedByTrust))
	}
	return violations
}

// stewardReleasePattern is a script running steward's release, through `go run` or a built "$steward".
var stewardReleasePattern = regexp.MustCompile(`steward"? release --version`)

// cleanCheckoutViolations holds that a job running steward's release downloads its artifacts outside the checkout:
// the release refuses a tree holding a file `HEAD` doesn't, so an artifact downloaded into it would stop the release
// before it stages or publishes anything.
func cleanCheckoutViolations(lines []workflowLine) []string {
	var violations []string
	releasing := 0
	for _, job := range workflowJobs(lines) {
		runsRelease := false
		for _, line := range lines[job.start:job.end] {
			runsRelease = runsRelease || stewardReleasePattern.MatchString(line.text)
		}
		if !runsRelease {
			continue
		}
		releasing++
		for _, step := range jobSteps(lines, job) {
			if !strings.HasPrefix(step.keys["uses"], "actions/download-artifact@") {
				continue
			}
			path := ""
			for _, line := range lines[step.start:step.end] {
				if key, value, _, isKey := mappingKey(line); isKey && key == "path" {
					path = withoutComment(value)
				}
			}
			if !strings.HasPrefix(path, "${{ runner.temp }}/") {
				violations = append(violations, fmt.Sprintf("line %d: the %s job runs steward's release and downloads "+
					"an artifact to %q, inside the checkout, where the release refuses a file HEAD doesn't hold",
					lines[step.start].number, job.name, path))
			}
		}
	}
	if releasing == 0 {
		violations = append(violations, "no job runs steward's release, so this rule read nothing")
	}
	return violations
}

// workflowRule is one rule, by the name its mutants refer to it by.
type workflowRule struct {
	name  string
	check func([]workflowLine) []string
}

// releaseWorkflowRules are release.yml's rules.
var releaseWorkflowRules = []workflowRule{
	{name: "OnMergeToMain", check: onMergeToMainViolations},
	{name: "TopLevelPermissionsEmpty", check: topLevelPermissionsViolations},
	{name: "EveryJobNamesItsPermissions", check: everyJobNamesItsPermissionsViolations},
	{name: "NoExpressionInRun", check: noExpressionInRunViolations},
	{name: "ActionsPinnedBySha", check: pinnedActionViolations},
	{name: "OneReleaseAtATime", check: oneReleaseAtATimeViolations},
	{name: "Switched", check: switchedViolations},
	{name: "BuildFromItsSubmodules", check: buildFromItsSubmodulesViolations},
	{name: "ReleaseOrder", check: releaseOrderViolations},
	{name: "LatestBehindTheComparison", check: latestBehindTheComparisonViolations},
	{name: "LatestReadFailsLoudly", check: latestReadFailsLoudlyViolations},
	{name: "NpmWaitsAndRepublishes", check: npmWaitsAndRepublishesViolations},
	{name: "SigstoreWritesRetry", check: sigstoreWritesRetryViolations},
	{name: "EneedauthNamed", check: eneedauthNamedViolations},
	{name: "CleanCheckout", check: cleanCheckoutViolations},
}

// releaseRetryWorkflowRules are release-retry.yml's: it holds a write permission too, so the same safety rules.
var releaseRetryWorkflowRules = []workflowRule{
	{name: "TopLevelPermissionsEmpty", check: topLevelPermissionsViolations},
	{name: "EveryJobNamesItsPermissions", check: everyJobNamesItsPermissionsViolations},
	{name: "NoExpressionInRun", check: noExpressionInRunViolations},
	{name: "ActionsPinnedBySha", check: pinnedActionViolations},
}

// workflowMutant is one edit of release.yml that loosens what its rule holds: from, which appears in the workflow
// exactly once, becomes to.
type workflowMutant struct {
	name string
	rule string
	from string
	to   string
}

// releaseWorkflowMutants are the edits each rule must refuse.
var releaseWorkflowMutants = []workflowMutant{
	{
		name: "a pull request triggers it beside the push",
		rule: "OnMergeToMain",
		from: "\non:\n    push:\n        branches: [main]\n",
		to:   "\non:\n    push:\n        branches: [main]\n    pull_request_target:\n",
	},
	{
		name: "a push to any branch releases",
		rule: "OnMergeToMain",
		from: "        branches: [main]\n",
		to:   "        branches: ['**']\n",
	},
	{
		name: "a button releases beside the push",
		rule: "OnMergeToMain",
		from: "\non:\n    push:\n",
		to:   "\non:\n    workflow_dispatch:\n    push:\n",
	},
	{
		name: "the top-level permissions are write-all",
		rule: "TopLevelPermissionsEmpty",
		from: "\npermissions: {}\n",
		to:   "\npermissions: write-all\n",
	},
	{
		name: "the top-level permissions are gone, so the repository default reaches every job",
		rule: "TopLevelPermissionsEmpty",
		from: "\npermissions: {}\n",
		to:   "\n",
	},
	{
		name: "the consumer job names no permissions",
		rule: "EveryJobNamesItsPermissions",
		from: "        # npm serves a publish minutes after taking it, so the wait is long.\n" +
			"        timeout-minutes: 45\n        permissions:\n            contents: read\n",
		to: "        # npm serves a publish minutes after taking it, so the wait is long.\n" +
			"        timeout-minutes: 45\n",
	},
	{
		name: "the version is pasted into the build script",
		rule: "NoExpressionInRun",
		from: `run: sh go/release/build.sh "$VERSION" "$GITHUB_SHA" dist/binaries`,
		to:   `run: sh go/release/build.sh "${{ needs.plan.outputs.version }}" "$GITHUB_SHA" dist/binaries`,
	},
	{
		name: "the commit is read from github.event in the draft",
		rule: "NoExpressionInRun",
		from: `--target "$GITHUB_SHA"`,
		to:   `--target "${{ github.event.after }}"`,
	},
	{
		name: "setup-go is pinned by its tag",
		rule: "ActionsPinnedBySha",
		from: "            - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n" +
			"              if: steps.switch.outputs.on == 'true'\n",
		to: "            - uses: actions/setup-go@v7.1.0\n              if: steps.switch.outputs.on == 'true'\n",
	},
	{
		name: "the first attest is pinned by a short sha",
		rule: "ActionsPinnedBySha",
		from: "continue-on-error: true\n" +
			"              uses: actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6 # v4.2.2\n" +
			"              with:\n                  subject-path: |\n                      dist/binaries/adamic-*\n" +
			"                      dist/binaries/SHA256SUMS\n                      dist/npm/*.tgz\n\n" +
			"            - name: Wait 30 s",
		to: "continue-on-error: true\n              uses: actions/attest@1e69f48 # v4.2.2\n" +
			"              with:\n                  subject-path: |\n                      dist/binaries/adamic-*\n" +
			"                      dist/binaries/SHA256SUMS\n                      dist/npm/*.tgz\n\n" +
			"            - name: Wait 30 s",
	},
	{
		name: "a third-party release action by its tag drafts the release",
		rule: "ActionsPinnedBySha",
		from: "            - name: Draft the release with its five files\n",
		to: "            - uses: softprops/action-gh-release@v2\n" +
			"            - name: Draft the release with its five files\n",
	},
	{
		name: "a running release is cancelled by the next push",
		rule: "OneReleaseAtATime",
		from: "    group: release\n    cancel-in-progress: false\n",
		to:   "    group: release\n    cancel-in-progress: true\n",
	},
	{
		name: "the workflow's concurrency group is gone",
		rule: "OneReleaseAtATime",
		from: "concurrency:\n    group: release\n    cancel-in-progress: false\n",
		to:   "",
	},
	{
		name: "the switch is never read",
		rule: "Switched",
		from: `                  if [ "$RELEASE_ON_MERGE" != "true" ]; then`,
		to:   `                  if false; then`,
	},
	{
		name: "the build runs whatever the plan says",
		rule: "Switched",
		from: "        needs: plan\n        if: needs.plan.outputs.release == 'true'\n",
		to:   "        needs: plan\n",
	},
	{
		name: "the build's checkout takes no submodules",
		rule: "BuildFromItsSubmodules",
		from: "                  fetch-depth: 1\n                  submodules: recursive\n",
		to:   "                  fetch-depth: 1\n",
	},
	{
		name: "the build doesn't prove go.work's modules are checked out",
		rule: "BuildFromItsSubmodules",
		from: "            - name: Prove the checkout holds every module go.work uses\n",
		to:   "            - name: List the submodules\n",
	},
	{
		name: "build.sh is handed a flag of the workflow's own",
		rule: "BuildFromItsSubmodules",
		from: `run: sh go/release/build.sh "$VERSION" "$GITHUB_SHA" dist/binaries`,
		to:   `run: GOFLAGS=-tags=fast sh go/release/build.sh "$VERSION" "$GITHUB_SHA" dist/binaries -x`,
	},
	{
		name: "the page doesn't wait for the clean machines",
		rule: "ReleaseOrder",
		from: "        needs: [plan, package, clean-machine]\n",
		to:   "        needs: [plan, package]\n",
	},
	{
		name: "npm publishes before the page",
		rule: "ReleaseOrder",
		from: "        needs: [plan, page]\n        environment: npm\n",
		to:   "        needs: [plan, package]\n        environment: npm\n",
	},
	{
		name: "npm publishes outside its environment",
		rule: "ReleaseOrder",
		from: "        needs: [plan, page]\n        environment: npm\n",
		to:   "        needs: [plan, page]\n",
	},
	{
		name: "the consumers don't wait for npm",
		rule: "ReleaseOrder",
		from: "        needs: [plan, npm]\n",
		to:   "        needs: [plan, page]\n",
	},
	{
		name: "the number comparison is gone",
		rule: "LatestBehindTheComparison",
		from: `if [ -z "$latestNumber" ] || [ "$latestNumber" -lt "$number" ]; then`,
		to:   "if true; then",
	},
	{
		name: "the comparison lets an equal number take latest",
		rule: "LatestBehindTheComparison",
		from: `-lt "$number" ]; then`,
		to:   `-le "$number" ]; then`,
	},
	{
		name: "publishing makes the release latest at once",
		rule: "LatestBehindTheComparison",
		from: "--draft=false --latest=false",
		to:   "--draft=false --latest",
	},
	{
		name: "publishing says nothing of latest, so GitHub makes it latest",
		rule: "LatestBehindTheComparison",
		from: "--draft=false --latest=false",
		to:   "--draft=false",
	},
	{
		name: "the draft is created as latest",
		rule: "LatestBehindTheComparison",
		from: "--draft \\\n",
		to:   "--draft \\\n                      --latest=true \\\n",
	},
	{
		name: "a failed read of the latest is swallowed",
		rule: "LatestReadFailsLoudly",
		from: `--jq '.tag_name' 2> "$RUNNER_TEMP/latest.err"); then`,
		to:   `--jq '.tag_name' 2> /dev/null || true); then`,
	},
	{
		name: "any failure to read the latest reads as no latest",
		rule: "LatestReadFailsLoudly",
		from: `elif grep -q "HTTP 404" "$RUNNER_TEMP/latest.err"; then`,
		to:   `elif true; then`,
	},
	{
		name: "a failure to read the latest goes on",
		rule: "LatestReadFailsLoudly",
		from: "so latest is left as it is\"\n                      exit 1\n",
		to:   "so latest is left as it is\"\n",
	},
	{
		name: "a package npm dropped is never published again",
		rule: "NpmWaitsAndRepublishes",
		from: "                      for round in 1 2 3; do\n" +
			"                          for name in \"$@\"; do\n" +
			"                              " + npmRepublish + "\n" +
			"                          done\n",
		to: "                      for name in \"$@\"; do\n" +
			"                          " + npmRepublish + "\n" +
			"                      done\n" +
			"                      for round in 1 2 3; do\n",
	},
	{
		name: "the rounds never wait for npm to serve",
		rule: "NpmWaitsAndRepublishes",
		from: `if "$steward" npm-served --version "$VERSION" --bound 10m --packages "$(IFS=,; printf '%s' "$*")"; then`,
		to:   `if true; then`,
	},
	{
		name: "the wait is an hour, not 10 minutes",
		rule: "NpmWaitsAndRepublishes",
		from: `npm-served --version "$VERSION" --bound 10m --packages "$(IFS=,; printf '%s' "$*")"`,
		to:   `npm-served --version "$VERSION" --bound 60m --packages "$(IFS=,; printf '%s' "$*")"`,
	},
	{
		name: "two rounds, not three",
		rule: "NpmWaitsAndRepublishes",
		from: "for round in 1 2 3; do",
		to:   "for round in 1 2; do",
	},
	{
		name: "the job goes on after the third round",
		rule: "NpmWaitsAndRepublishes",
		from: "after three rounds, so the release is not out\"\n                      exit 1\n",
		to:   "after three rounds, so the release is not out\"\n",
	},
	{
		name: "the shim publishes before the dispatcher",
		rule: "NpmWaitsAndRepublishes",
		from: "                  publish_until_served \"$(package_name dist/npm/adamic)\"\n" +
			"                  publish_until_served \"$(package_name dist/npm/shim)\"\n",
		to: "                  publish_until_served \"$(package_name dist/npm/shim)\"\n" +
			"                  publish_until_served \"$(package_name dist/npm/adamic)\"\n",
	},
	{
		name: "the job's ceiling cuts the rounds short",
		rule: "NpmWaitsAndRepublishes",
		from: "        timeout-minutes: 140\n",
		to:   "        timeout-minutes: 30\n",
	},
	{
		name: "the first attest failing fails the job, so it is never tried again",
		rule: "SigstoreWritesRetry",
		from: "              id: attest-first\n              continue-on-error: true\n",
		to:   "              id: attest-first\n",
	},
	{
		name: "the last attest's failure is ignored",
		rule: "SigstoreWritesRetry",
		from: "            - name: Attest every binary, the checksums and the npm tarballs, a last time\n",
		to: "            - name: Attest every binary, the checksums and the npm tarballs, a last time\n" +
			"              continue-on-error: true\n",
	},
	{
		name: "the last attest comes a second after the second, not 90",
		rule: "SigstoreWritesRetry",
		from: "              run: sleep 90\n",
		to:   "              run: sleep 1\n",
	},
	{
		name: "the second attest attests only the binaries",
		rule: "SigstoreWritesRetry",
		from: "              id: attest-second\n              if: steps.attest-first.outcome != 'success'\n" +
			"              continue-on-error: true\n" +
			"              uses: actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6 # v4.2.2\n" +
			"              with:\n                  subject-path: |\n                      dist/binaries/adamic-*\n" +
			"                      dist/binaries/SHA256SUMS\n                      dist/npm/*.tgz\n",
		to: "              id: attest-second\n              if: steps.attest-first.outcome != 'success'\n" +
			"              continue-on-error: true\n" +
			"              uses: actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6 # v4.2.2\n" +
			"              with:\n                  subject-path: |\n                      dist/binaries/adamic-*\n",
	},
	{
		name: "each package's publish is tried once",
		rule: "SigstoreWritesRetry",
		from: npmPublishAttempts,
		to:   "for attempt in 1; do",
	},
	{
		name: "a failed publish is asked again at once",
		rule: "SigstoreWritesRetry",
		from: npmPublishPause,
		to:   ":",
	},
	{
		name: "an ENEEDAUTH is retried like any failure",
		rule: "EneedauthNamed",
		from: npmStillToPublish + "\n                              exit 1\n",
		to:   npmStillToPublish + "\n",
	},
	{
		name: "an ENEEDAUTH is never read",
		rule: "EneedauthNamed",
		from: npmRefusedByTrust,
		to:   "if false; then",
	},
	{
		name: "an ENEEDAUTH is read from steward's report",
		rule: "EneedauthNamed",
		from: npmRefusedByTrust,
		to:   `if grep -q ENEEDAUTH "$RUNNER_TEMP/publish.log"; then`,
	},
	{
		name: "npm's words are never logged",
		rule: "EneedauthNamed",
		from: "                  " + npmLogged + "\n",
		to:   "",
	},
	{
		name: "the npm job downloads the release into its checkout",
		rule: "CleanCheckout",
		from: "                  name: release\n                  path: ${{ runner.temp }}/release\n",
		to:   "                  name: release\n",
	},
	{
		name: "the package job downloads the binaries into its checkout",
		rule: "CleanCheckout",
		from: "                  pattern: binaries-*\n                  path: ${{ runner.temp }}/binaries\n",
		to:   "                  pattern: binaries-*\n",
	},
	{
		name: "the refusal names no trusted publisher",
		rule: "EneedauthNamed",
		from: npmTrustedPublisher,
		to:   `trusted_publisher="npm"`,
	},
}

// readWorkflowFile reads a workflow, failing the test when it can't.
func readWorkflowFile(test *testing.T, path string) string {
	test.Helper()
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}

// The release workflows hold every rule.
func TestReleaseWorkflowsHoldTheirRules(test *testing.T) {
	test.Parallel()
	// Reads: .github/workflows/release.yml
	// Reads: .github/workflows/release-retry.yml
	for path, rules := range map[string][]workflowRule{
		releaseWorkflowPath:      releaseWorkflowRules,
		releaseRetryWorkflowPath: releaseRetryWorkflowRules,
	} {
		lines := readWorkflowLines(readWorkflowFile(test, path))
		for _, rule := range rules {
			for _, violation := range rule.check(lines) {
				test.Errorf("%s: %s: %s", filepath.Base(path), rule.name, violation)
			}
		}
	}
}

// Every rule refuses each of its mutants of the real release.yml, and every rule has one, so no rule passes by reading
// nothing.
func TestReleaseWorkflowRulesRefuseTheirMutants(test *testing.T) {
	test.Parallel()
	// Reads: .github/workflows/release.yml
	source := readWorkflowFile(test, releaseWorkflowPath)
	refusals := map[string]int{}
	for _, mutant := range releaseWorkflowMutants {
		refusals[mutant.rule]++
	}
	rules := map[string]func([]workflowLine) []string{}
	for _, rule := range releaseWorkflowRules {
		rules[rule.name] = rule.check
		if refusals[rule.name] == 0 {
			test.Errorf("%s has no mutant, so it hasn't been shown to refuse anything", rule.name)
		}
	}
	for _, mutant := range releaseWorkflowMutants {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			if count := strings.Count(source, mutant.from); count != 1 {
				test.Fatalf("the mutant's text appears %d times in release.yml, and must appear once; move the "+
					"mutant to the workflow's text:\n%s", count, mutant.from)
			}
			check, found := rules[mutant.rule]
			if !found {
				test.Fatalf("no rule is named %s", mutant.rule)
			}
			if violations := check(readWorkflowLines(strings.Replace(source, mutant.from, mutant.to, 1))); len(
				violations,
			) == 0 {
				test.Fatalf("%s passed the mutant, which it exists to refuse", mutant.rule)
			}
		})
	}
}
