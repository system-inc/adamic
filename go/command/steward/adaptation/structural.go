package adaptation

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// adapterCodeExtensions are the extensions of an adapter's own code, which apply.py runs and its tests require.
var adapterCodeExtensions = []string{".cjs", ".js", ".mjs"}

// A digest helper: a line binding a name to something that makes a digest, `const pin = ... createHash ...`, or a
// function whose body makes one, `function pin(...) { ... createHash ... }`.
var (
	digestHelperBinding  = regexp.MustCompile(`(?m)^.*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=[^;\n]*createHash.*$`)
	digestHelperFunction = regexp.MustCompile(`function\s+([A-Za-z_$][\w$]*)\s*\([^)]*\)\s*\{[^}]*createHash[^}]*\}`)
)

// wholeFileText is a digest input that is a whole file's text, by how adapters read one: the file read from disk, a
// source file's whole text, or its full text.
var wholeFileText = regexp.MustCompile(`readFileSync|fs\.read|getFullText\s*\(|\bsourceFile\.text\b|\bfile\.text\b|` +
	`\bsource\.text\b|getSourceFile\s*\([^()]*\)\s*\.\s*(?:getText\s*\(|text\b)`)

// sourceFileBinding is a name the code binds to a TypeScript SourceFile, which is a whole file: its getText( or text is
// the file's text.
var sourceFileBinding = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=[^;\n]*\b(?:createSourceFile|` +
	`getSourceFile)\s*\(`)

// namedCall is a call of a function or a method by its name, the name its first group.
var namedCall = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*\(`)

// textRead is a read of a name's text, `<name>.getText(` or `<name>.text`, the name its first group.
var textRead = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*\.\s*(?:getText\s*\(|text\b)`)

// isAdapterCode says the file is code in an adapter's own directory that pins its input: an adapter module, never
// test.cjs, which is the output test's, nor a script in a subdirectory, such as a proof that compares two trees.
func isAdapterCode(file treeFile, adapter string) bool {
	if !file.directlyIn(adapter) || path.Base(file.path) == outputTestName {
		return false
	}
	for _, extension := range adapterCodeExtensions {
		if strings.HasSuffix(file.path, extension) {
			return true
		}
	}
	return false
}

// digestInputs are each digest input the code holds: the argument of every `.update(` and of every call to a function
// it defines that makes a digest, each helper's own definition taken out first, since a helper's parameter says
// nothing of what its callers hash. An argument is read to its closing parenthesis on its own line.
func digestInputs(code string) []string {
	helpers := map[string]bool{}
	for _, found := range digestHelperBinding.FindAllStringSubmatch(code, -1) {
		helpers[found[1]] = true
	}
	for _, found := range digestHelperFunction.FindAllStringSubmatch(code, -1) {
		helpers[found[1]] = true
	}
	body := digestHelperFunction.ReplaceAllString(digestHelperBinding.ReplaceAllString(code, ""), "")
	var inputs []string
	for _, match := range namedCall.FindAllStringSubmatchIndex(body, -1) {
		name, after := body[match[2]:match[3]], precedingByte(body, match[2])
		// A digest's input: `.update(`'s argument, or a call of a helper by its own name, never a member of the same
		// name.
		if !(name == "update" && after == '.') && !(helpers[name] && !identifierByte(after) && after != '.') {
			continue
		}
		depth, cursor := 1, match[1]
		for cursor < len(body) && depth > 0 && body[cursor] != '\n' {
			switch body[cursor] {
			case '(':
				depth++
			case ')':
				depth--
			}
			cursor++
		}
		inputs = append(inputs, strings.TrimSpace(body[match[1]:max(match[1], cursor-1)]))
	}
	return inputs
}

// wholeFileInput says a digest input is, as far as the text shows, a whole file's text: one read whole, or a
// SourceFile's text through a name the code bound to one. False holds nothing, since an input the text can't place
// may still be a whole file; only a sure one is a red.
func wholeFileInput(argument string, sourceFiles []string) bool {
	if wholeFileText.MatchString(argument) {
		return true
	}
	for _, match := range textRead.FindAllStringSubmatchIndex(argument, -1) {
		before := precedingByte(argument, match[2])
		if slices.Contains(sourceFiles, argument[match[2]:match[3]]) && !identifierByte(before) && before != '.' {
			return true
		}
	}
	return false
}

// precedingByte is the byte before index in text, a space at its start.
func precedingByte(text string, index int) byte {
	if index == 0 {
		return ' '
	}
	return text[index-1]
}

// identifierByte says the byte can be part of a JavaScript name: a letter, a digit, an underscore or a dollar sign.
func identifierByte(character byte) bool {
	return character == '_' || character == '$' || (character >= '0' && character <= '9') ||
		(character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
}

// checkStructure is the structural rule over the adapter code the change adds or edits: an adapter pins its input by
// the nodes it edits, never by a digest of a whole file, since adapters run in name order and a whole-file pin refuses
// the apply once an earlier adapter edits that file. codes are each changed code file's text, by its path. Each digest
// whose input the text shows is a whole file is a red on the file.
func checkStructure(codes map[string]string, paths []string) []report.Finding {
	var reds []report.Finding
	for _, codePath := range paths {
		code := codes[codePath]
		var sourceFiles []string
		for _, found := range sourceFileBinding.FindAllStringSubmatch(code, -1) {
			sourceFiles = append(sourceFiles, found[1])
		}
		for _, argument := range digestInputs(code) {
			if !wholeFileInput(argument, sourceFiles) {
				continue
			}
			reds = append(reds, report.Finding{
				File: new(codePath),
				Rule: "AdapterPinsAWholeFile",
				Message: fmt.Sprintf("hashes %q, a whole file's text: pin the input by the nodes the adapter edits "+
					"(their kind and text), since an earlier adapter in name order may edit the same file and a "+
					"whole-file pin then refuses the apply", argument),
			})
		}
	}
	return reds
}
