package module_graph

import (
	"fmt"
	"slices"
	"strings"
)

// moduleVerbs are the directives that name a module by its path first, each of which belongs to that module's value
// alone: every other directive belongs to the graph's.
var moduleVerbs = map[string]bool{"require": true, "exclude": true, "replace": true}

// A goModDirective is one directive of a go.mod or go.work: its verb, the arguments after it, and the line it sits
// on, by number and as written, for an error to name.
type goModDirective struct {
	verb      goModToken
	arguments []goModToken
	line      int
	text      string
}

// goModDirectives are a go.mod's or go.work's directives in file order, read as FileReplacements' comment says: a
// line's tokens, comments dropped, or each line of a verb's ( block, which carries the verb that opened it. A one-line
// block with nothing in it, replace (), is no directive.
func goModDirectives(content []byte) ([]goModDirective, error) {
	var found []goModDirective
	// block is the verb of the ( block the line is in, its text alone: a block opened by a quoted verb reads as the
	// unquoted one, as FileReplacements always read it.
	var block *goModToken
	for number, line := range strings.Split(string(content), "\n") {
		lineTokens, goModTokensError := goModTokens(line)
		if goModTokensError != nil {
			return nil, fmt.Errorf("line %d: %w", number+1, goModTokensError)
		}
		switch {
		case len(lineTokens) == 0:
		case block != nil && lineTokens[0].is(")"):
			block = nil
		case block != nil:
			found = append(found, goModDirective{verb: *block, arguments: lineTokens, line: number + 1, text: line})
		case len(lineTokens) == 3 && lineTokens[1].is("(") && lineTokens[2].is(")"):
		case len(lineTokens) == 2 && lineTokens[1].is("("):
			block = &goModToken{text: lineTokens[0].text}
		default:
			found = append(
				found,
				goModDirective{verb: lineTokens[0], arguments: lineTokens[1:], line: number + 1, text: line},
			)
		}
	}
	return found, nil
}

// arrow is where a replace directive's => sits among its arguments, after the old path and its version, if any, and
// before the new path and its version, if any, or why go doesn't read it as a replace.
func (directive goModDirective) arrow() (int, error) {
	arrow := slices.IndexFunc(
		directive.arguments,
		func(token goModToken) bool { return token.text == "=>" && !token.quoted },
	)
	if arrow < 1 || arrow > 2 || len(directive.arguments) < arrow+2 || len(directive.arguments) > arrow+3 {
		return 0, fmt.Errorf(
			"line %d: a replace go doesn't read: %s",
			directive.line,
			strings.TrimSpace(directive.text),
		)
	}
	return arrow, nil
}

// names says whether the directive is a require, exclude or replace of exactly the module at path.
func (directive goModDirective) names(path string) bool {
	return moduleVerbs[directive.verb.text] && len(directive.arguments) > 0 && directive.arguments[0].text == path
}

// pins are the modules at versions a require, exclude or replace directive names, each its path and version joined by
// a space: a replacement's old side when it names a version, and its new side when that is a module.
func (directive goModDirective) pins() []string {
	arguments := directive.arguments
	if directive.verb.text != "replace" {
		if len(arguments) < 2 {
			return nil
		}
		return []string{arguments[0].text + " " + arguments[1].text}
	}
	arrow, arrowError := directive.arrow()
	if arrowError != nil {
		return nil
	}
	var pins []string
	if arrow == 2 {
		pins = append(pins, arguments[0].text+" "+arguments[1].text)
	}
	if len(arguments) == arrow+3 {
		pins = append(pins, arguments[arrow+1].text+" "+arguments[arrow+2].text)
	}
	return pins
}

// String is the directive as one line, comments dropped and a block's verb carried in: each token as written, a
// quoted one quoted again, so a quoted ( stays a path.
func (directive goModDirective) String() string {
	words := []string{directive.verb.spelled()}
	for _, token := range directive.arguments {
		words = append(words, token.spelled())
	}
	return strings.Join(words, " ")
}
