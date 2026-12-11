package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// castFailedSource lies at line 3, holding a Square where line 5's cast claims a Circle. Its repair builds a
// Circle, so the same cast is true.
const castFailedSource = "type Circle = { readonly kind: 'Circle'; readonly radius: number };\n" +
	"type Square = { readonly kind: 'Square'; readonly side: number };\n" +
	"const shape: Circle | Square = { kind: 'Square', side: 1 };\n" +
	"console.log('42');\n" +
	"const circle = shape as Circle;\n" +
	"console.log(`${circle.radius}`);\n"

// castFailedStopMessage is the tag test's stop for line 5's cast.
const castFailedStopMessage = "adamic: panic: cast failed: this Circle | Square is not a Circle\n"

// castFailedFixture is the cast_failed form's entry for castFailedSource, at name, ruled on #b5w3ycg: the as
// keyword of line 5 starts at column 22.
func castFailedFixture(name string) ([]byte, negativeWitness, negativeWitnessList) {
	source := []byte(castFailedSource)
	from, to := "kind: 'Square', side: 1", "kind: 'Circle', radius: 1"
	witness := negativeWitness{
		Form:       castFailedForm,
		RulingTask: "#b5w3ycg",
		Ruling: "Adamic, Nov 16, applying Adamic.md#casts.union-member-downcast and " +
			"Adamic.md#principles.inserted-checks-counted",
		Declaration:       "corpus/" + name + ":5",
		Column:            22,
		DeclaredType:      "Circle",
		RepairFrom:        from,
		RepairTo:          to,
		TypeCorrectSha256: contentHash([]byte(strings.ReplaceAll(castFailedSource, from, to))),
		Exit:              70,
		Stderr:            castFailedStopMessage,
	}
	return source, witness, negativeWitnessList{
		Comment:   "Adding an entry is a ruling routed to @system_adamic",
		Witnesses: map[string]negativeWitness{contentHash(source): witness},
	}
}

// Only the tag test's own message qualifies, its claimed type as the declared type, under a named ruling with
// a column and a .ts declaration; and only this form names a column. Mutant: dropping supportedCastFailed's
// .ts test accepts the .a declaration.
func TestNegativeCastFailedMetadata(test *testing.T) {
	test.Parallel()
	source, witness, list := castFailedFixture("input.ts")
	path := filepath.Join(test.TempDir(), "negatives.json")
	writeNegativeList(test, path, list)
	if _, readNegativeWitnessesError := readNegativeWitnesses(path); readNegativeWitnessesError != nil {
		test.Fatal("ruled cast_failed witness rejected:", readNegativeWitnessesError)
	}
	if validateWitnessSourceError := validateWitnessSource(source, witness); validateWitnessSourceError != nil {
		test.Fatal("ruled cast_failed source rejected:", validateWitnessSourceError)
	}
	for name, change := range map[string]func(*negativeWitness){
		"compiler bug": func(witness *negativeWitness) {
			witness.Stderr = "adamic: panic: compiler bug: cast failed: this Circle | Square is not a Circle\n"
		},
		"another guard": func(witness *negativeWitness) {
			witness.Stderr = "adamic: panic: field read failed: shape.radius is not a number; expected number, found undefined\n"
		},
		"another claim":  func(witness *negativeWitness) { witness.DeclaredType = "Square" },
		"two lines":      func(witness *negativeWitness) { witness.Stderr += witness.Stderr },
		"wrong exit":     func(witness *negativeWitness) { witness.Exit = 1 },
		"no ruling":      func(witness *negativeWitness) { witness.Ruling = "" },
		"no column":      func(witness *negativeWitness) { witness.Column = 0 },
		"no repair":      func(witness *negativeWitness) { witness.RepairTo = witness.RepairFrom },
		".a declaration": func(witness *negativeWitness) { witness.Declaration = "corpus/input.a:5" },
		"checked with column": func(witness *negativeWitness) {
			_, checked, _ := checkedBoundaryFixture(test)
			*witness = checked
			witness.Column = 3
		},
	} {
		bad := witness
		change(&bad)
		writeNegativeList(
			test,
			path,
			negativeWitnessList{Comment: list.Comment, Witnesses: map[string]negativeWitness{contentHash(source): bad}},
		)
		if _, readNegativeWitnessesError := readNegativeWitnesses(path); readNegativeWitnessesError == nil {
			test.Errorf("%s accepted", name)
		}
	}
}

// The stop names no position, so the entry's column must be where an as cast's keyword starts, and the repair
// must replace one place and keep that cast. Mutant: castAt accepting any column whose line holds " as "
// accepts the shifted columns.
func TestNegativeCastFailedPosition(test *testing.T) {
	test.Parallel()
	source, witness, _ := castFailedFixture("input.ts")
	for name, change := range map[string]func(*negativeWitness){
		"column before": func(witness *negativeWitness) { witness.Column = 21 },
		"column after":  func(witness *negativeWitness) { witness.Column = 23 },
		"another line":  func(witness *negativeWitness) { witness.Declaration = "corpus/input.ts:4" },
		"cast removed": func(
			witness *negativeWitness,
		) {
			witness.RepairFrom, witness.RepairTo = "shape as Circle", "shape"
		},
		"two places": func(witness *negativeWitness) {
			witness.RepairFrom, witness.RepairTo = "readonly", "readonly "
		},
	} {
		bad := witness
		change(&bad)
		bad.TypeCorrectSha256 = contentHash(repairedSource(source, bad))
		if validateWitnessSourceError := validateWitnessSource(source, bad); validateWitnessSourceError == nil {
			test.Errorf("%s accepted", name)
		}
	}
	for name, line := range map[string]string{
		"as in a string": "const note = 'shape as Circle';",
		"a name":         "const alias = shape;",
	} {
		if column := strings.Index(line, "as") + 1; castAt(line, column) {
			test.Errorf("%s: castAt accepted %q at %d", name, line, column)
		}
	}
	for _, line := range []string{
		"const circle = shape as Circle;",
		"return (value) as Circle;",
		"const first = list[0]\tas Circle;",
	} {
		if column := strings.LastIndex(line, "as ") + 1; !castAt(line, column) {
			test.Errorf("castAt refused the cast in %q at %d", line, column)
		}
	}
}

// The stop names no position, and it names the concrete target rather than the text written, so a witness
// holds one cast: any other word as refuses it, wherever it sits, strings and comments included, and only
// as const and names holding the letters are kept (Compiler on #s1gqkzm). Mutant: otherAs finding nothing
// accepts every "refused" row.
func TestNegativeCastFailedOneCast(test *testing.T) {
	test.Parallel()
	_, witness, _ := castFailedFixture("input.ts")
	for name, testCase := range map[string]struct {
		added   string
		refused bool
	}{
		"same cast after":       {"const again = shape as Circle;\n", true},
		"same cast in a call":   {"console.log((shape as Circle).kind);\n", true},
		"opening target":        {"const either = shape as Circle | Square;\n", true},
		"another target":        {"const other = shape as Square;\n", true},
		"an alias":              {"type C = Circle;\nconst aliased = shape as C;\n", true},
		"a generic":             {"function claim<T>(value: unknown): T { return value as T; }\n", true},
		"a parenthesized type":  {"const wrapped = shape as (Circle);\n", true},
		"a line-final as":       {"const broken = shape as\n  Circle;\n", true},
		"a template before":     {"const text = `s` as string;\n", true},
		"the word in a comment": {"// read as the circle it claims to be\n", true},
		"as const":              {"const sizes = [1, 2] as const;\nconst tight = [3]  as\tconst;\n", false},
		"names holding as":      {"const alias = 1, cast = 2, has = 3, asCircle = 4, $as = 5, as_ = 6;\n", false},
	} {
		source := []byte(castFailedSource + testCase.added)
		bad := witness
		bad.TypeCorrectSha256 = contentHash(repairedSource(source, bad))
		validateWitnessSourceError := validateWitnessSource(source, bad)
		if testCase.refused && (validateWitnessSourceError == nil ||
			!strings.Contains(validateWitnessSourceError.Error(), "holds another as")) {
			test.Errorf("%s: a second as accepted: %v", name, validateWitnessSourceError)
		}
		if !testCase.refused && validateWitnessSourceError != nil {
			test.Errorf("%s: refused: %v", name, validateWitnessSourceError)
		}
	}
}

// castFailedCommand runs the command on castFailedSource held at corpus/<name> under an entry declaring
// corpus/<declared>, with a compiler whose backends print printed and then stop at the cast whenever the lie
// is in the program.
func castFailedCommand(test *testing.T, name, declared, printed string) (observation, report) {
	test.Helper()
	dir, _, base, head := commandFixture(test)
	source, witness, list := castFailedFixture(declared)
	list.Witnesses[contentHash(source)] = witness
	lie := `grep -q "kind: 'Square', side: 1" "$2"`
	writeExecutable(test, head, "#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) if "+
		lie+
		"; then echo '// STOP'; else echo '// GO'; fi;;\nbuild) if "+
		lie+
		"; then printf '#!/bin/sh\\nprintf \""+
		strings.ReplaceAll(printed, "\n", "\\n")+
		"\"\\necho \""+
		strings.TrimSuffix(castFailedStopMessage, "\n")+
		"\" >&2\\nexit 70\\n' > \"$4.tmp\"; else printf '#!/bin/sh\\necho 42\\necho 1\\n' > \"$4.tmp\"; fi && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n")
	node := "import {readFileSync} from 'node:fs';const s=readFileSync(process.argv[2],'utf8');" +
		"if(s.includes('// STOP')){process.stdout.write(" +
		jsString(test, printed) +
		");console.error(" +
		jsString(test, strings.TrimSuffix(castFailedStopMessage, "\n")) +
		");process.exit(70);}" +
		"console.log('42');console.log(s.includes(\"kind: 'Square', side: 1\")?'undefined':'1');\n"
	for path, data := range map[string]string{"corpus/" + name: string(source), "go/tests/oracle/node/node.mjs": node} {
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(data), 0o755); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if name != "input.a" {
		if _, gitError := git(dir, "rm", "-q", "corpus/input.a"); gitError != nil {
			test.Fatal(gitError)
		}
	}
	writeNegativeList(test, filepath.Join(dir, "go/tests/admission/negative-witnesses.json"), list)
	if _, gitError := git(
		dir,
		"add",
		"corpus/"+name,
		"go/tests/oracle/node/node.mjs",
		"go/tests/admission/negative-witnesses.json",
	); gitError != nil {
		test.Fatal(gitError)
	}
	if _, gitError := git(dir, "commit", "-qm", "cast_failed witness"); gitError != nil {
		test.Fatal(gitError)
	}
	sha, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--corpus",
		"corpus",
		"--json",
	)
	var report report
	if name != declared {
		return observation, report
	}
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr, observation.Stdout)
	}
	return observation, report
}

// jsString is text as a JavaScript string literal.
func jsString(test *testing.T, text string) string {
	test.Helper()
	data, encodeError := json.Marshal(text)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return string(data)
}

// A ruled cast stop whose backends printed what Node printed up to the cast, and whose repair keeps the cast
// and agrees with Node, is a witness. Backends that printed what Node never did fail the run, and so does a
// .a program holding the same bytes. Mutants: dropping acceptsNegativeWitness's prefix test accepts the
// "41" row; dropping run's .ts test accepts the .a row.
func TestNegativeCastFailedCommand(test *testing.T) {
	test.Parallel()
	observation, report := castFailedCommand(test, "input.ts", "input.ts", "42\n")
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.AcceptedWitnesses != 1 ||
		len(report.Programs) != 1 ||
		!report.Programs[0].NegativeWitness ||
		report.Programs[0].RepairAgree == nil ||
		!*report.Programs[0].RepairAgree {
		test.Fatal("ruled cast_failed witness not accepted", observation, report)
	}
	observation, report = castFailedCommand(test, "input.ts", "input.ts", "41\n")
	if observation.Exit == 0 ||
		report.Verdict != "fail" ||
		report.AcceptedWitnesses != 0 ||
		report.Programs[0].NegativeWitness {
		test.Fatal("backends that printed what Node never did were accepted", observation, report)
	}
	observation, _ = castFailedCommand(test, "input.a", "input.ts", "42\n")
	if observation.Exit != 1 || !strings.Contains(observation.Stderr, "a cast_failed witness is .ts alone") {
		test.Fatal("a .a program holding a cast_failed witness's bytes was accepted", observation)
	}
}
