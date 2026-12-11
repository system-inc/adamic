package closure

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
)

// A CorpusPin is a commit of an upstream repository whose files the tests read as their corpus.
type CorpusPin struct {
	Name   string `json:"name"`
	Commit string `json:"commit"`
}

// corpusPinsFile is where the tree declares its corpus pins, as constants named <repository>Commit.
const corpusPinsFile = "go/tests/helpers/corpus_files/files.go"

// readCorpusPins is every top-level constant of corpusPinsFile whose name ends in Commit, in the file's order, read
// by Go's own parser: a commented-out line, or a constant inside a function, is no pin, and a pin a regular expression
// would miss for its spelling (a const block, a raw string) is still read. Each must be a string naming a full
// commit.
func readCorpusPins(top string) ([]CorpusPin, error) {
	files := token.NewFileSet()
	parsed, parseError := parser.ParseFile(files, filepath.Join(top, filepath.FromSlash(corpusPinsFile)), nil,
		parser.SkipObjectResolution)
	if parseError != nil {
		return nil, parseError
	}
	pins := []CorpusPin{}
	for _, declaration := range parsed.Decls {
		general, isGeneral := declaration.(*ast.GenDecl)
		if !isGeneral || general.Tok != token.CONST {
			continue
		}
		for _, specification := range general.Specs {
			value, isValue := specification.(*ast.ValueSpec)
			if !isValue {
				continue
			}
			for index, name := range value.Names {
				if !strings.HasSuffix(name.Name, "Commit") {
					continue
				}
				if index >= len(value.Values) {
					return nil, fmt.Errorf("%s: %s has no value of its own", corpusPinsFile, name.Name)
				}
				literal, isLiteral := value.Values[index].(*ast.BasicLit)
				if !isLiteral || literal.Kind != token.STRING {
					return nil, fmt.Errorf("%s: %s is no string literal", corpusPinsFile, name.Name)
				}
				commit, unquoteError := strconv.Unquote(literal.Value)
				if unquoteError != nil {
					return nil, fmt.Errorf("%s: %s: %w", corpusPinsFile, name.Name, unquoteError)
				}
				if !fullCommit.MatchString(commit) {
					return nil, fmt.Errorf("%s: %s is %q, no full commit", corpusPinsFile, name.Name, commit)
				}
				pins = append(pins, CorpusPin{Name: name.Name, Commit: commit})
			}
		}
	}
	if len(pins) == 0 {
		return nil, fmt.Errorf("%s declares no constant named <repository>Commit", corpusPinsFile)
	}
	return pins, nil
}
