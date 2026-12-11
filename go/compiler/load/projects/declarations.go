package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/json_format"
)

// regexpLibraryHeader opens regexp_library.d.ts, saying what writes it and why it exists. Each header is a block
// comment, the form cohere's nexus/consistency-no-long-line-comment asks of a comment past four lines, so cohere
// leaves the written file alone.
const regexpLibraryHeader = `/*
 * Written by go/compiler/load/projects (go run ./go/compiler/load/projects) from Load's
 * corrections to TypeScript's bundled library, in go/compiler/load/regexp_library.go, and held to them by
 * TestTheRootProjectsAreLoadsOwn: change a correction there and run the generator, never edit this.
 *
 * Load's checker reads the corrected library in place of the published one. Each correction that widens what a
 * program may write is declared here as an overload of the member it corrects, under the name of the file it
 * corrects, so tsc in the projects accepts what Load's checker accepts: a later declaration's overloads are tried
 * first.
 */
`

// hostAxiomHeader opens host_axioms.d.ts, saying what writes it and why it exists.
const hostAxiomHeader = `/*
 * Written by go/compiler/load/projects (go run ./go/compiler/load/projects) from Load's
 * corrections to @types/node, in go/compiler/load/host_axioms.json, and held to them by TestTheRootProjectsAreLoadsOwn:
 * change a correction there and run the generator, never edit this.
 *
 * Load's checker reads the corrected declarations in place of the published ones. Each correction that widens what a
 * program may pass is declared here as an overload of the global function it corrects, under the file and line it
 * corrects, so tsc in the Node project accepts what Load's checker accepts. A correction that makes a member optional
 * isn't declared: TypeScript requires every declaration of a member to agree on whether it's optional, and the
 * published member, always present, accepts what the optional one does but for a delete of it or a test of a
 * method's presence that never calls it (TS2790, TS2774), which expected_diagnostics.json would list.
 */
`

// libraryInterface is a top-level interface's first line in a bundled library file, its name and type parameters,
// then what it extends, which a declaration merged into it leaves out.
var libraryInterface = regexp.MustCompile(`^interface ([A-Za-z0-9_]+(?:<[^>]*>)?)(?: extends [^{]*)? \{$`)

// regexpLibraryDeclarations is regexp_library.d.ts: each line of the bundled library a widening correction changes,
// as Load serves it, declared in an interface of the same name and type parameters as the one it's in.
func regexpLibraryDeclarations() ([]byte, error) {
	var builder strings.Builder
	builder.WriteString(regexpLibraryHeader)
	declared := map[string]bool{}
	for _, correction := range load.RegexpLibraryCorrections() {
		if !correction.Widens {
			continue
		}
		for _, file := range correction.Files {
			published, found := load.BundledLibraryFile(file)
			if !found {
				return nil, fmt.Errorf("TypeScript's bundled library has no %s", file)
			}
			lines := strings.Split(strings.ReplaceAll(published, "\r\n", "\n"), "\n")
			for index, line := range lines {
				where := fmt.Sprintf("%s:%d", file, index+1)
				if !strings.Contains(line, correction.Published) || declared[where] {
					continue
				}
				declared[where] = true
				// The file alone names it in the declaration: a line number would move with every release of the
				// library, where the member it corrects doesn't.
				container, containerError := enclosing(lines, index)
				if containerError != nil {
					return nil, fmt.Errorf("%s: %w", where, containerError)
				}
				match := libraryInterface.FindStringSubmatch(container)
				if match == nil {
					return nil, fmt.Errorf("%s: a correction outside a top-level interface, in %q", where, container)
				}
				served := strings.TrimSpace(load.CorrectRegexpLibrary(file, line))
				if strings.Contains(served, "\n") {
					return nil, fmt.Errorf("%s: a correction that serves more than one line", where)
				}
				member, layoutError := laidOut(served, strings.Repeat(" ", json_format.IndentWidth))
				if layoutError != nil {
					return nil, fmt.Errorf("%s: %w", where, layoutError)
				}
				fmt.Fprintf(&builder, "\n// %s\ninterface %s {\n%s}\n", file, match[1], member)
			}
		}
	}
	return []byte(builder.String()), nil
}

// hostAxiomDeclarations is host_axioms.d.ts: each line of @types/node a correction widens, as Load serves it, declared
// as a global function. A widening correction anywhere but a function in a declare global block is an error, since a
// declaration of it here would mean something else.
func hostAxiomDeclarations(repository string) ([]byte, error) {
	var builder strings.Builder
	builder.WriteString(hostAxiomHeader)
	files, filesError := load.NodeHostAxiomFiles()
	if filesError != nil {
		return nil, filesError
	}
	for _, file := range files {
		published, readError := os.ReadFile(filepath.Join(repository, nodeTypesDirectory, filepath.FromSlash(file)))
		if readError != nil {
			return nil, readError
		}
		corrected, correctError := load.CorrectNodeHostAxioms(file, string(published))
		if correctError != nil {
			return nil, correctError
		}
		publishedLines := strings.Split(string(published), "\n")
		correctedLines := strings.Split(corrected, "\n")
		if len(publishedLines) != len(correctedLines) {
			return nil, fmt.Errorf("%s: a correction that changes how many lines the file has", file)
		}
		for index := range publishedLines {
			if publishedLines[index] == correctedLines[index] ||
				madeOptional(publishedLines[index], correctedLines[index]) {
				continue
			}
			where := fmt.Sprintf("%s:%d", file, index+1)
			container, containerError := enclosing(publishedLines, index)
			if containerError != nil {
				return nil, fmt.Errorf("%s: %w", where, containerError)
			}
			served := strings.TrimSpace(correctedLines[index])
			if container != "declare global {" || !strings.HasPrefix(served, "function ") {
				return nil, fmt.Errorf(
					"%s: a widening correction that isn't a function in a declare global block",
					where,
				)
			}
			member, layoutError := laidOut("declare "+served, "")
			if layoutError != nil {
				return nil, fmt.Errorf("%s: %w", where, layoutError)
			}
			fmt.Fprintf(&builder, "\n// %s\n%s", where, member)
		}
	}
	return []byte(builder.String()), nil
}

// madeOptional reports whether corrected is published with one question mark added, a member made optional.
func madeOptional(published string, corrected string) bool {
	for index := range len(corrected) {
		if corrected[index] == '?' && corrected[:index]+corrected[index+1:] == published {
			return true
		}
	}
	return false
}

// enclosing is the declaration a line of a declaration file is in: the nearest line before it that starts in the first
// column, which in TypeScript's and @types/node's files opens the top-level declaration whose members are indented.
func enclosing(lines []string, index int) (string, error) {
	for previous := index - 1; previous >= 0; previous-- {
		line := strings.TrimSuffix(lines[previous], "\r")
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if line == "}" {
			return "", fmt.Errorf("a line outside any declaration")
		}
		return line, nil
	}
	return "", fmt.Errorf("a line before any declaration")
}

// laidOut is one member at indent as cohere's formatter (Prettier) lays it out, each line ending in a newline: on one
// line when it fits within the print width, and otherwise its parameters one a line, each followed by a comma, and a
// parameter that still doesn't fit and whose type is an object type broken the same way, a member a line. A member
// that fits neither is an error, since its layout is one this doesn't know.
func laidOut(member string, indent string) (string, error) {
	if utf8.RuneCountInString(indent+member) <= json_format.PrintWidth {
		return indent + member + "\n", nil
	}
	open, closing, found := parameterList(member)
	if !found {
		return "", fmt.Errorf("a member too long for one line, with no parameters to break: %s", member)
	}
	var builder strings.Builder
	builder.WriteString(indent + member[:open+1] + "\n")
	parameterIndent := indent + strings.Repeat(" ", json_format.IndentWidth)
	for _, parameter := range splitTopLevel(member[open+1:closing], ',') {
		if utf8.RuneCountInString(parameterIndent+parameter+",") <= json_format.PrintWidth {
			builder.WriteString(parameterIndent + parameter + ",\n")
			continue
		}
		name, typeText, _ := strings.Cut(parameter, ": ")
		if !strings.HasPrefix(typeText, "{") || !strings.HasSuffix(typeText, "}") {
			return "", fmt.Errorf("a parameter too long for one line that isn't an object type: %s", parameter)
		}
		builder.WriteString(parameterIndent + name + ": {\n")
		memberIndent := parameterIndent + strings.Repeat(" ", json_format.IndentWidth)
		for _, objectMember := range splitTopLevel(typeText[1:len(typeText)-1], ';') {
			if utf8.RuneCountInString(memberIndent+objectMember+";") > json_format.PrintWidth {
				return "", fmt.Errorf("an object type's member too long for one line: %s", objectMember)
			}
			builder.WriteString(memberIndent + objectMember + ";\n")
		}
		builder.WriteString(parameterIndent + "},\n")
	}
	builder.WriteString(indent + member[closing:] + "\n")
	return builder.String(), nil
}

// parameterList is where a member's own parameter list opens and closes: the first parenthesis outside any bracket,
// past a computed name like [Symbol.replace] or type parameters, and the one that closes it.
func parameterList(member string) (int, int, bool) {
	depth := 0
	open := -1
	for index, character := range member {
		switch {
		case character == '(' && depth == 0 && open < 0:
			open = index
			depth++
		case isOpening(member, index):
			depth++
		case isClosing(member, index):
			depth--
			if depth == 0 && open >= 0 && character == ')' {
				return open, index, true
			}
		}
	}
	return 0, 0, false
}

// splitTopLevel is text cut at each separator outside any bracket, each part trimmed, empty parts left out.
func splitTopLevel(text string, separator byte) []string {
	parts := []string{}
	depth := 0
	start := 0
	for index := range len(text) {
		switch {
		case isOpening(text, index):
			depth++
		case isClosing(text, index):
			depth--
		case text[index] == separator && depth == 0:
			if part := strings.TrimSpace(text[start:index]); part != "" {
				parts = append(parts, part)
			}
			start = index + 1
		}
	}
	if part := strings.TrimSpace(text[start:]); part != "" {
		parts = append(parts, part)
	}
	return parts
}

// isOpening reports whether text opens a bracket at index: a parenthesis, square bracket, brace or type argument list.
func isOpening(text string, index int) bool {
	return strings.IndexByte("([{<", text[index]) >= 0
}

// isClosing reports whether text closes a bracket at index, where an arrow's > closes none.
func isClosing(text string, index int) bool {
	if text[index] == '>' {
		return index == 0 || text[index-1] != '='
	}
	return strings.IndexByte(")]}", text[index]) >= 0
}
