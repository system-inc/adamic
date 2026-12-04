package lint

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// typedRuleGapHeading is `GAPS.md` 6, the rules cohere judges only with a type checker.
const typedRuleGapHeading = "## 6. Rules cohere judges only with a type checker (#45rq89s)"

// typedRuleGapWitnesses are the rules whose owned witnesses report nothing on either side, by `GAPS.md` 6: Go judges
// them only with a type checker, and stage 1 has none. TestOwnedWitnesses accepts a silent witness for these alone,
// and TestNoWrapperObjectTypesWaitsForATypeChecker holds the list to the gap.
var typedRuleGapWitnesses = map[string]bool{"@typescript-eslint/no-wrapper-object-types": true}

// noCheckerDeclaration is how context.ts says stage 1 has no type checker. When #45rq89s gives it one, this line
// changes, and the gap below has to close with it.
const noCheckerDeclaration = "readonly hasTypeChecker: boolean = false;"

// TestNoWrapperObjectTypesWaitsForATypeChecker holds `GAPS.md` 6 in place. Go's no-wrapper-object-types returns no
// listeners without a checker, the port takes the same branch, and so every agreement the rule is in compares two
// empty answers. That is a skip in effect, so this test ends in a skip named for the gap, which the census counts.
// Before it does, it fails if the port reports the rule without a checker, or if the gap's entry is missing while
// stage 1 still has no checker.
func TestNoWrapperObjectTypesWaitsForATypeChecker(test *testing.T) {
	test.Parallel()
	contextSource, readError := os.ReadFile("context.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Contains(contextSource, []byte(noCheckerDeclaration)) {
		test.Fatalf(
			"context.ts no longer declares %q: if stage 1 has a type checker now, port scope.IsGlobalName into "+
				"no-wrapper-object-types, give its oracle the checker, close GAPS.md 6 and remove this test",
			noCheckerDeclaration,
		)
	}
	gaps, readError := os.ReadFile("GAPS.md")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, required := range []string{
		typedRuleGapHeading,
		"`@typescript-eslint/no-wrapper-object-types`: its checks compare nothing with",
		"TestNoWrapperObjectTypesWaitsForATypeChecker",
	} {
		if !bytes.Contains(gaps, []byte(required)) {
			test.Fatalf("GAPS.md is missing %q while stage 1 has no type checker", required)
		}
	}

	// The silent-witness exception names this rule and nothing else, so the gap can't widen to another rule quietly.
	if len(typedRuleGapWitnesses) != 1 || !typedRuleGapWitnesses["@typescript-eslint/no-wrapper-object-types"] {
		test.Fatalf(
			"typedRuleGapWitnesses is %v, where GAPS.md 6 names no-wrapper-object-types alone",
			typedRuleGapWitnesses,
		)
	}

	// The rule's witnesses name the wrappers, so a port that reported without a checker would print its finding.
	binary, _ := ownedWitnessProducts(test, packageDirectory)
	var rows []string
	for _, source := range ownedWitnesses(test, packageDirectory, "typescript-no-wrapper-object-types") {
		rows = append(rows, source+"\t@typescript-eslint/no-wrapper-object-types")
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	output := ownedWitnessExecute(test, timeoutContext, binary, "--manifest", manifest(test, rows)).output
	// Each row ends in its fixed text, so counting those says the port answered every witness.
	answered := 0
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "fixed\t") {
			answered++
		}
	}
	if answered != len(rows) {
		test.Fatalf("the port answered %d of %d witnesses:\n%s", answered, len(rows), output)
	}
	if bytes.Contains(output, []byte("  @typescript-eslint/no-wrapper-object-types  ")) {
		test.Fatalf("the port reports no-wrapper-object-types without a type checker, which Go never does:\n%s", output)
	}
	test.Skip(
		"GAPS.md 6: no-wrapper-object-types is judged only with a type checker, which stage 1 lacks until " +
			"#45rq89s, so its agreements compare nothing with nothing",
	)
}
