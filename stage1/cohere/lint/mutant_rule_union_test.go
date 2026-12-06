package lint

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/stage1/cohere/lint/registry"
)

type mutantRuleOwner struct{ name, slug string }

// Read the actual gate-visible functions and their helper arguments. A second
// maintained list could agree with itself while a real wrapper dropped a rule.
func mutantRuleDeclarations(test *testing.T, prefix, helper string) []mutantRuleOwner {
	test.Helper()
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "mutant_rule_shards_test.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	var owners []mutantRuleOwner
	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, prefix) {
			continue
		}
		if function.Body == nil || len(function.Body.List) != 2 {
			test.Fatalf("%s must parallelize then call its shared helper", function.Name.Name)
		}
		// The receiver and the helper's argument must be the wrapper's own test handle, whatever it is named.
		if len(function.Type.Params.List) != 1 || len(function.Type.Params.List[0].Names) != 1 {
			test.Fatalf("%s must take one named test handle", function.Name.Name)
		}
		handle := function.Type.Params.List[0].Names[0].Name
		first, ok := function.Body.List[0].(*ast.ExprStmt)
		if !ok {
			test.Fatalf("%s does not parallelize first", function.Name.Name)
		}
		parallel, ok := first.X.(*ast.CallExpr)
		if !ok {
			test.Fatalf("%s does not parallelize first", function.Name.Name)
		}
		selector, ok := parallel.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Parallel" || len(parallel.Args) != 0 {
			test.Fatalf("%s does not parallelize first", function.Name.Name)
		}
		receiver, ok := selector.X.(*ast.Ident)
		if !ok || receiver.Name != handle {
			test.Fatalf("%s parallelizes the wrong receiver", function.Name.Name)
		}
		second, ok := function.Body.List[1].(*ast.ExprStmt)
		if !ok {
			test.Fatalf("%s does not call its shared helper", function.Name.Name)
		}
		call, ok := second.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			test.Fatalf("%s does not call its shared helper", function.Name.Name)
		}
		callee, ok := call.Fun.(*ast.Ident)
		if !ok || callee.Name != helper {
			test.Fatalf("%s calls the wrong helper", function.Name.Name)
		}
		argument, ok := call.Args[0].(*ast.Ident)
		if !ok || argument.Name != handle {
			test.Fatalf("%s passes the wrong test", function.Name.Name)
		}
		literal, ok := call.Args[1].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			test.Fatalf("%s needs a literal rule slug", function.Name.Name)
		}
		slug, unquoteError := strconv.Unquote(literal.Value)
		if unquoteError != nil {
			test.Fatal(unquoteError)
		}
		owners = append(owners, mutantRuleOwner{function.Name.Name, slug})
	}
	return owners
}

// ruleSlugTestWords spells the slugs whose hyphenated words are abbreviations, since a test name is read by the
// house's vocabulary and a slug is upstream's. no-var and vars-on-top mean JavaScript's var keyword, which has no
// longer word, so they take the keyword's own spellings (VarKeyword, VarDeclarations), and forward-ref keeps React's
// forwardRef while the ref it must use is a reference.
var ruleSlugTestWords = map[string]string{
	"no-cond-assign":             "NoConditionAssign",
	"no-var":                     "NoVarKeyword",
	"react-forward-ref-uses-ref": "ReactForwardRefUsesReference",
	"vars-on-top":                "VarDeclarationsOnTop",
}

// ruleSlugTestName is the test a rule's slug names in a per-rule family: the prefix, then each hyphenated part of the
// slug with its first letter capitalized, so "no-underscore-dangle" under "TestMutants" is
// TestMutantsNoUnderscoreDangle, or the slug's spelling in ruleSlugTestWords, so "no-var" is TestMutantsNoVarKeyword.
func ruleSlugTestName(prefix, slug string) string {
	if words, spelled := ruleSlugTestWords[slug]; spelled {
		return prefix + words
	}
	var name strings.Builder
	name.WriteString(prefix)
	for _, part := range strings.Split(slug, "-") {
		if part != "" {
			name.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return name.String()
}

func checkMutantRuleUnion(descriptors []registry.Descriptor, owners []mutantRuleOwner, prefix string) error {
	want := make(map[string]bool, len(descriptors))
	for _, descriptor := range descriptors {
		if want[descriptor.Slug] {
			return fmt.Errorf("duplicate registry mutant %s", descriptor.Slug)
		}
		want[descriptor.Slug] = true
	}
	seen := make(map[string]bool, len(owners))
	// Capitalizing drops the hyphens, so two slugs can name one wrapper ("rule-1b" and "rule1b"); each wrapper name
	// owns one slug, or a wrapper could answer for a rule it never calls.
	named := make(map[string]string, len(owners))
	for _, owner := range owners {
		if !want[owner.slug] {
			return fmt.Errorf("unexpected mutant shard %s", owner.slug)
		}
		if seen[owner.slug] {
			return fmt.Errorf("duplicate mutant shard %s", owner.slug)
		}
		if owner.name != ruleSlugTestName(prefix, owner.slug) {
			return fmt.Errorf("%s calls the wrong rule %s", owner.name, owner.slug)
		}
		if other, ok := named[owner.name]; ok {
			return fmt.Errorf("%s names both %s and %s", owner.name, other, owner.slug)
		}
		named[owner.name] = owner.slug
		seen[owner.slug] = true
	}
	for _, descriptor := range descriptors {
		if !seen[descriptor.Slug] {
			return fmt.Errorf("missing mutant shard %s", descriptor.Slug)
		}
	}
	if len(owners) != len(descriptors) {
		return fmt.Errorf("mutant union has %d owners, want %d", len(owners), len(descriptors))
	}
	return nil
}

func TestMutantsUnion(test *testing.T) {
	test.Parallel()
	// Discover validates the owned mutant.json for every registry rule, including
	// the JSX canary previously skipped by the parent TestMutants.
	descriptors := prepareRegistry(test, packageDirectory)
	shards := mutantRuleDeclarations(test, "TestMutants", "mutantRuleShard")
	products := mutantRuleDeclarations(test, "TestProduct_LintMutant", "requireMutantRuleProduct")
	for _, group := range []struct {
		owners []mutantRuleOwner
		prefix string
	}{{shards, "TestMutants"}, {products, "TestProduct_LintMutant"}} {
		if checkMutantRuleUnionError := checkMutantRuleUnion(
			descriptors,
			group.owners,
			group.prefix,
		); checkMutantRuleUnionError != nil {
			test.Fatal(checkMutantRuleUnionError)
		}
	}
	if checkMutantRuleUnion(descriptors, shards[1:], "TestMutants") == nil {
		test.Fatal("missing rule survived the union check")
	}
	repeated := append(append([]mutantRuleOwner(nil), shards...), shards[0])
	if checkMutantRuleUnion(descriptors, repeated, "TestMutants") == nil {
		test.Fatal("duplicate rule survived the union check")
	}
	wrong := append([]mutantRuleOwner(nil), shards...)
	wrong[0].slug = "unregistered-planted-rule"
	if checkMutantRuleUnion(descriptors, wrong, "TestMutants") == nil {
		test.Fatal("unexpected rule survived the union check")
	}
	wrong = append([]mutantRuleOwner(nil), shards...)
	wrong[0].name = "TestMutantsPlantedWrongWrapper"
	if checkMutantRuleUnion(descriptors, wrong, "TestMutants") == nil {
		test.Fatal("wrong wrapper survived the union check")
	}
	// Two registered slugs that capitalize to one wrapper name, each claimed by that one name.
	sharing := append(
		append([]registry.Descriptor(nil), descriptors...),
		registry.Descriptor{Slug: "planted-rule-1b"},
		registry.Descriptor{Slug: "planted-rule1b"},
	)
	shared := append(
		append([]mutantRuleOwner(nil), shards...),
		mutantRuleOwner{"TestMutantsPlantedRule1b", "planted-rule-1b"},
		mutantRuleOwner{"TestMutantsPlantedRule1b", "planted-rule1b"},
	)
	if checkMutantRuleUnion(sharing, shared, "TestMutants") == nil {
		test.Fatal("one wrapper name for two rules survived the union check")
	}
	test.Logf(
		"mutant union: %d registry mutants exactly once in %d rule shards; %d matching product declarations",
		len(descriptors),
		len(shards),
		len(products),
	)
}

func TestMutantsPlantedFailure(test *testing.T) {
	test.Parallel()
	const slug = "no-underscore-dangle"
	const shard = "TestMutantsNoUnderscoreDangle"
	descriptor := mutantRuleDescriptor(test, slug)
	change := mutantRuleMutation(test, descriptor)
	// Prepare the same declared products independently before the probe's work.
	lintGoOracleProduct(test)
	mutantRuleProduct(test, slug)
	binary, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	for _, side := range []string{"Node", "emitted JavaScript"} {
		// No timeout context surrounds a setup child. Its test timeout and Loom's
		// whole-unit ceiling bound it; its own work deadline starts after fetching.
		command := exec.CommandContext(
			test.Context(),
			binary,
			"-test.run=^"+shard+"$",
			"-test.skip=^TestProduct_",
			"-test.timeout=90s",
			"-test.v",
		)
		command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		command.Cancel = func() error {
			killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
			if killError == syscall.ESRCH {
				return os.ErrProcessDone
			}
			return killError
		}
		command.Env = append(os.Environ(), "ADAMIC_MUTANT_SHARD_PROBE="+slug+":"+side)
		// Read through child_guard.Capture, to its end with no WaitDelay deciding when: exec's copying under a
		// one-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a second after the
		// child exited, an error that reads as the child's failure here whatever it exited with, beside output cut
		// short (#n3gk22h's shape).
		stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
		output := append(stdout, stderr...)
		if captureError == nil {
			test.Fatalf("planted %s mutant survivor passed", side)
		}
		message := change.Name + " mutant survived on " + side
		if !bytes.Contains(output, []byte(message)) ||
			bytes.Count(output, []byte("--- FAIL: "+shard+" ")) != 1 ||
			bytes.Count(output, []byte("--- FAIL:")) != 1 {
			test.Fatalf("wrong failure for planted %s survivor: %v\n%s", side, captureError, output)
		}
		test.Logf("planted %s survivor caught by %s", side, shard)
	}
}
