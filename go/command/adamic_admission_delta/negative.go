package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type negativeWitness struct {
	// Form is empty for the literal type lies, checkedBoundaryForm or castFailedForm.
	Form              string `json:"form,omitempty"`
	RulingTask        string `json:"ruling_task"`
	Ruling            string `json:"ruling,omitempty"`
	Declaration       string `json:"declaration"`
	DeclaredType      string `json:"declared_type"`
	RepairFrom        string `json:"repair_from"`
	RepairTo          string `json:"repair_to"`
	TypeCorrectSha256 string `json:"type_correct_sha256"`
	Exit              int    `json:"exit"`
	Stderr            string `json:"stderr"`
	// Column is castFailedForm's alone: where, on Declaration's line, the cast's as keyword starts, 1-based. The
	// cast's message carries no position, so the entry states it and the tool holds the source to it.
	Column int `json:"column,omitempty"`
}
type negativeWitnessList struct {
	Comment   string                     `json:"_comment"`
	Witnesses map[string]negativeWitness `json:"witnesses"`
}

// castFailedForm is a .ts program that lies about a declared type and stops at the tag test a cast inserts
// (Adamic.md#casts.union-member-downcast, Oct 6), applied by Adamic on #b5w3ycg (Nov 16) as one of
// Adamic.md#principles.inserted-checks-counted's inserted checks. The stop names no position, so the entry names the
// cast's line and column, and its one-place repair keeps that cast and agrees with Node, which shows the check doesn't
// fire on a true claim. In .a these casts are refused, so an entry is .ts alone.
const castFailedForm = "cast_failed"

func contentHash(source []byte) string {
	hash := sha256.Sum256(source)
	return fmt.Sprintf("%x", hash)
}
func validContentHash(hash string) bool {
	decoded, decodeStringError := hex.DecodeString(hash)
	return decodeStringError == nil && len(decoded) == sha256.Size && hash == strings.ToLower(hash)
}
func readNegativeWitnesses(path string) (negativeWitnessList, error) {
	var list negativeWitnessList
	data, readError := os.ReadFile(path)
	if readError != nil {
		return list, readError
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&list); decodeError != nil {
		return list, decodeError
	}
	var extra json.RawMessage
	if decodeError := decoder.Decode(&extra); decodeError != io.EOF {
		return list, fmt.Errorf("negative witness list has trailing JSON")
	}
	if !strings.Contains(list.Comment, "Adding an entry is a ruling") ||
		!strings.Contains(list.Comment, "@system_adamic") ||
		list.Witnesses == nil {
		return list, fmt.Errorf("negative witness list needs its ruling header and witnesses object")
	}
	for hash, witness := range list.Witnesses {
		if !validContentHash(hash) ||
			!validContentHash(witness.TypeCorrectSha256) ||
			witness.TypeCorrectSha256 == hash {
			return list, fmt.Errorf("invalid negative or type-correct content hash %q", hash)
		}
		if _, listed := list.Witnesses[witness.TypeCorrectSha256]; listed {
			return list, fmt.Errorf("type-correct program cannot be listed: %s", witness.TypeCorrectSha256)
		}
		if !strings.HasPrefix(witness.RulingTask, "#") ||
			len(witness.RulingTask) < 2 ||
			witness.Exit != 70 ||
			!strings.HasPrefix(witness.Stderr, "adamic: panic: ") ||
			!strings.HasSuffix(witness.Stderr, "\n") ||
			strings.Count(witness.Stderr, "\n") != 1 {
			return list, fmt.Errorf("negative witness needs ruling task, exit 70 and exact stop message: %s", hash)
		}
		if _, declarationLineError := declarationLine(witness.Declaration); declarationLineError != nil {
			return list, declarationLineError
		}
		if !supportedLie(witness) {
			return list, fmt.Errorf("unsupported type lie or repair: %s", hash)
		}
		if witness.Form != castFailedForm && witness.Column != 0 {
			return list, fmt.Errorf("only a cast_failed witness names a column: %s", hash)
		}
	}
	return list, nil
}

// checkedBoundaryForm is a type lie a checked boundary catches (#995z2fa, Adamic, Oct 25): a value a
// checked cast let in, stopped at a checked view's own read or write with that check's located message.
// An element read through a checked view's array field is the same hatch (#6wfvfhm, Adamic, Nov 6).
// Its repair is arbitrary text, so the run holds the repaired copy to Node as well.
const checkedBoundaryForm = "checked_boundary"

// checkedBoundaryStop is the view check's message, and only it: a field read's or an element read's, while
// a compiler-bug panic or any other guard never qualifies. Its expected and found types are what the
// declaration is tied to. The pattern grew by exactly that alternation (#6wfvfhm), so every field read
// stop matches as it did.
var checkedBoundaryStop = regexp.MustCompile(
	`^adamic: panic: (?:field|element) read failed: [^\n]* expected ([^,\n]+), found ([^\n]+)\n$`,
)

// elementReadStop opens an element read's stop, whose expected type is the declared array's element.
const elementReadStop = "adamic: panic: element read failed: "

// castFailedStop is the tag test's message and only it, its claimed type second: a compiler-bug panic or
// any other guard never qualifies.
var castFailedStop = regexp.MustCompile(`^adamic: panic: cast failed: this ([^\n]+) is not a ([^\n]+)\n$`)

func supportedLie(witness negativeWitness) bool {
	switch witness.Form {
	case "":
		return supportedLiteralLie(witness)
	case checkedBoundaryForm:
		return supportedCheckedBoundary(witness)
	case castFailedForm:
		return supportedCastFailed(witness)
	}
	return false
}

// A cast_failed entry names its ruling, a .ts declaration, a column, and as its declared type the type the
// stop says the cast claimed.
func supportedCastFailed(witness negativeWitness) bool {
	stop := castFailedStop.FindStringSubmatch(witness.Stderr)
	if witness.Ruling == "" ||
		stop == nil ||
		strings.Contains(witness.Stderr, "compiler bug") ||
		witness.DeclaredType != stop[2] ||
		witness.Column < 1 {
		return false
	}
	at := strings.LastIndex(witness.Declaration, ":")
	if at <= 0 || !strings.HasSuffix(witness.Declaration[:at], ".ts") {
		return false
	}
	return witness.RepairFrom != "" && witness.RepairTo != "" && witness.RepairFrom != witness.RepairTo
}

// castAt says an as cast's keyword starts at column, 1-based, on line: the word as, after whitespace or a
// closing bracket and before whitespace, so a name holding "as" (alias, cast) never reads as one, and outside
// any string, so an odd count of one quote before it refuses it. It reads the line's text, not a parse: the
// stop's exact message and the repair agreeing with Node carry the rest of the proof.
func castAt(line string, column int) bool {
	start := column - 1
	if start < 1 ||
		start+3 > len(line) ||
		line[start:start+2] != "as" ||
		(line[start+2] != ' ' && line[start+2] != '\t') {
		return false
	}
	for _, quote := range []string{"'", `"`, "`"} {
		if strings.Count(line[:start], quote)%2 != 0 {
			return false
		}
	}
	previous := line[start-1]
	return previous == ' ' || previous == '\t' || previous == ')' || previous == ']'
}

// otherAs names the line of a word as in lines other than the one at line and column, or 0: one cast per
// witness (Compiler on #s1gqkzm). The stop names no position, and it names the concrete target rather than
// the text written, so an alias, a generic T, a parenthesized target or a line break can stop with the same
// message. Both producers of that message lower an as expression, and a witness is self-contained, so a
// source with no other word as holds no other cast that could stop. The word stands anywhere, strings and
// comments included, with no identifier byte on either side; only as const, which lowers to its value and
// checks nothing, is passed over. The cost is a refusal, never a wrong accept.
func otherAs(lines []string, line, column int) int {
	for index, text := range lines {
		for start := 0; start+2 <= len(text); start++ {
			if text[start:start+2] != "as" ||
				(start > 0 && identifierByte(text[start-1])) ||
				(start+2 < len(text) && identifierByte(text[start+2])) {
				continue
			}
			if index+1 == line && start+1 == column {
				continue
			}
			rest := strings.TrimLeft(text[start+2:], " \t")
			if after, constant := strings.CutPrefix(
				rest,
				"const",
			); constant && rest != text[start+2:] && (after == "" || !identifierByte(after[0])) {
				continue
			}
			return index + 1
		}
	}
	return 0
}

// identifierByte says a byte can stand in a TypeScript name, so a word beside it is part of that name.
func identifierByte(character byte) bool {
	return character == '_' ||
		character == '$' ||
		('0' <= character && character <= '9') ||
		('a' <= character && character <= 'z') ||
		('A' <= character && character <= 'Z')
}

// repairRuns says a form's repair is arbitrary text, so the run holds the repaired copy to Node as well.
func repairRuns(form string) bool {
	return form == checkedBoundaryForm || form == castFailedForm
}

// A checked boundary's entry names its ruling, and the declared type it states is the one the stop
// expected, for a read, or found in the slot, for a write.
func supportedCheckedBoundary(witness negativeWitness) bool {
	stop := checkedBoundaryStop.FindStringSubmatch(witness.Stderr)
	if witness.Ruling == "" ||
		stop == nil ||
		strings.Contains(witness.Stderr, "compiler bug") ||
		witness.DeclaredType == "" {
		return false
	}
	if witness.DeclaredType != stop[1] && witness.DeclaredType != stop[2] {
		return false
	}
	return witness.RepairFrom != "" && witness.RepairTo != "" && witness.RepairFrom != witness.RepairTo
}

// declaresRuledType says the declaration line states the stop's expected type: a declaration of exactly
// that type, or an optional field, whose read expects its declared type plus undefined (#1yr7rdh, Adamic,
// Oct 28). A required field's read expects exactly its declared type. An element read's stop expects the
// element type, so it's declared by an array of exactly that element (#6wfvfhm, Adamic, Nov 6), spelled
// readonly T[], T[] or ReadonlyArray<T>, or readonly (T)[] for a union, where a bare T[] would bind the
// brackets to the last member alone. The pattern opens at the colon, so name?: readonly T[] declares it too.
// A field read's stop is never declared by an array, nor an element read's by its bare type. Every pattern quotes the
// declared type, so the error is a pattern that didn't compile, which the caller refuses the witness on.
func declaresRuledType(declaration, declared string, element bool) (bool, error) {
	if element {
		spellings := []string{
			`readonly ` + regexp.QuoteMeta(declared) + `\[\]`,
			regexp.QuoteMeta(declared) + `\[\]`,
			`ReadonlyArray<` + regexp.QuoteMeta(declared) + `>`,
		}
		if strings.Contains(declared, " | ") {
			spellings = []string{
				`readonly \(` + regexp.QuoteMeta(declared) + `\)\[\]`,
				`ReadonlyArray<` + regexp.QuoteMeta(declared) + `>`,
			}
		}
		return regexp.MatchString(`: (`+strings.Join(spellings, "|")+`)(;|,| })`, declaration)
	}
	exact, exactError := regexp.MatchString(`: `+regexp.QuoteMeta(declared)+`[ ;]`, declaration)
	if exactError != nil || exact {
		return exact, exactError
	}
	present, optional := strings.CutSuffix(declared, " | undefined")
	if !optional {
		return false, nil
	}
	return regexp.MatchString(`\?: `+regexp.QuoteMeta(present)+`(;|,| })`, declaration)
}

// repairedSource is the type-correct copy: every RepairFrom replaced with RepairTo.
func repairedSource(source []byte, witness negativeWitness) []byte {
	return bytes.ReplaceAll(source, []byte(witness.RepairFrom), []byte(witness.RepairTo))
}
func declarationLine(declaration string) (int, error) {
	at := strings.LastIndex(declaration, ":")
	if at <= 0 {
		return 0, fmt.Errorf("declaration must name file:line")
	}
	line, parseError := strconv.Atoi(declaration[at+1:])
	if parseError != nil || line < 1 {
		return 0, fmt.Errorf("declaration must name file:line")
	}
	return line, nil
}

// These literal contradictions do not ask the TypeScript checker to prove its own assertions.
// Other forms need a new ruling and a corresponding independent evidence validator.
func supportedLiteralLie(witness negativeWitness) bool {
	switch witness.DeclaredType {
	case "string":
		return (witness.RepairFrom == "undefined!" || witness.RepairFrom == "null!") && witness.RepairTo == `"ready"`
	case "number":
		return witness.RepairFrom == "return 'wrong';" && witness.RepairTo == "return 1;"
	}
	return false
}

// moduleSyntax is the word import or export anywhere in a source, which a self-contained witness never holds.
var moduleSyntax = regexp.MustCompile(`\b(import|export)\b`)

// ruledCallbackLie is the one literal callback type lie ruled for a declared number, whole: a callback's string
// read back through unknown and cast to number on line 3.
const ruledCallbackLie = "function lookAhead(callback:()=>unknown):unknown {return callback();}\n" +
	"function misfit():unknown {return 'wrong';}\n" +
	"const result=lookAhead(misfit) as number;\n" +
	"console.log(String(result));\n"

func validateWitnessSource(source []byte, witness negativeWitness) error {
	if moduleSyntax.Match(source) {
		return fmt.Errorf("negative witnesses must be self-contained")
	}
	if !supportedLie(witness) {
		return fmt.Errorf("unsupported type lie or repair")
	}
	line, declarationLineError := declarationLine(witness.Declaration)
	if declarationLineError != nil {
		return declarationLineError
	}
	lines := strings.Split(string(source), "\n")
	if line > len(lines) {
		return fmt.Errorf("violated declaration is outside the source")
	}
	declaration := lines[line-1]
	if witness.Form == checkedBoundaryForm {
		declared, declaresRuledTypeError := declaresRuledType(
			declaration,
			witness.DeclaredType,
			strings.HasPrefix(witness.Stderr, elementReadStop),
		)
		if declaresRuledTypeError != nil {
			return fmt.Errorf("reading the violated declaration's ruled type: %w", declaresRuledTypeError)
		}
		if !declared {
			return fmt.Errorf("violated declaration does not declare its ruled type")
		}
		if bytes.Count(source, []byte(witness.RepairFrom)) != 1 {
			return fmt.Errorf("a checked boundary's repair must replace exactly one place")
		}
	} else if witness.Form == castFailedForm {
		if !castAt(declaration, witness.Column) {
			return fmt.Errorf("no as cast starts at %s:%d", witness.Declaration, witness.Column)
		}
		if other := otherAs(lines, line, witness.Column); other != 0 {
			return fmt.Errorf(
				"line %d holds another as, so the stop could be its: a cast_failed witness holds one cast",
				other,
			)
		}
		if bytes.Count(source, []byte(witness.RepairFrom)) != 1 {
			return fmt.Errorf("a cast_failed repair must replace exactly one place")
		}
		repairedLines := strings.Split(string(repairedSource(source, witness)), "\n")
		if line > len(repairedLines) || !castAt(repairedLines[line-1], witness.Column) {
			return fmt.Errorf("a cast_failed repair must keep the cast at %s:%d", witness.Declaration, witness.Column)
		}
	} else if witness.DeclaredType == "string" {
		pattern := `^(let [A-Za-z_$][A-Za-z0-9_$]*: string = ` +
			regexp.QuoteMeta(witness.RepairFrom) +
			`;|class [A-Za-z_$][A-Za-z0-9_$]* \{ [A-Za-z_$][A-Za-z0-9_$]*: string = ` +
			regexp.QuoteMeta(witness.RepairFrom) +
			`; \})$`
		lie, matchError := regexp.MatchString(pattern, declaration)
		if matchError != nil {
			return fmt.Errorf("reading the declared string's ruled literal type lie: %w", matchError)
		}
		if !lie {
			return fmt.Errorf("declared string does not contain its ruled literal type lie")
		}
	} else if string(source) != ruledCallbackLie || line != 3 {
		return fmt.Errorf("declared number does not contain its ruled literal callback type lie")
	}
	repaired := repairedSource(source, witness)
	if bytes.Equal(source, repaired) || contentHash(repaired) != witness.TypeCorrectSha256 {
		return fmt.Errorf("type-correct repair hash differs")
	}
	return nil
}
func acceptsNegativeWitness(witness negativeWitness, root string, node, javascript, native observation) bool {
	// Source Node must finish. Engine failures belong to ordinary Node agreement.
	if node.Error != "" || node.Exit != 0 {
		return false
	}
	message := strings.ReplaceAll(witness.Stderr, "{root}", root)
	for _, backend := range []observation{javascript, native} {
		if backend.Error != "" || backend.Exit != witness.Exit || backend.Stderr != message {
			return false
		}
	}
	// A listed stop is still required to agree between the backends on stdout. A cast's stop comes where Node,
	// which erases the cast, goes on, so the backends printed what Node printed up to it.
	if witness.Form == castFailedForm && !strings.HasPrefix(node.Stdout, javascript.Stdout) {
		return false
	}
	return javascript.Stdout == native.Stdout
}

// Paths schedule rechecks only; exemption still comes exclusively from contentHash.
// Otherwise a repaired placeholder already admitted on base could evade the oracle.
func negativeRelated(path string, source []byte, list negativeWitnessList) bool {
	hash := contentHash(source)
	for ruledHash, witness := range list.Witnesses {
		at := strings.LastIndex(witness.Declaration, ":")
		if hash == ruledHash || hash == witness.TypeCorrectSha256 || (at > 0 && path == witness.Declaration[:at]) {
			return true
		}
	}
	return false
}
