package plan

import (
	"errors"
	"go/ast"
	"go/scanner"
	"go/token"
	"go/types"
)

// launchSource is one Go file of the candidate, parsed: its path, its bytes, its syntax and the file set its positions
// are in, or the error that kept go/parser from reading it whole.
type launchSource struct {
	path       string
	content    []byte
	file       *ast.File
	fileSet    *token.FileSet
	parseError error
}

// line is the line, counting from 1, a position of the file is on.
func (source launchSource) line(position token.Pos) uint64 {
	return uint64(source.fileSet.Position(position).Line)
}

// text is the source node spans, as written.
func (source launchSource) text(node ast.Node) string {
	start := source.fileSet.Position(node.Pos()).Offset
	end := source.fileSet.Position(node.End()).Offset
	return string(source.content[start:end])
}

// parseErrorLine is the line of the first error go/parser found, 0 when it names none.
func (source launchSource) parseErrorLine() uint64 {
	var problems scanner.ErrorList
	if errors.As(source.parseError, &problems) && len(problems) > 0 && problems[0].Pos.Line > 0 {
		return uint64(problems[0].Pos.Line)
	}
	return 0
}

// typeChecked is what go/types records of the file read alone, each import an empty package importer hands it: the
// object each identifier uses, and each expression's type and constant value. Its errors are ignored, since a file
// read without its package's other files and without what its imports declare names much go/types can't find; what
// it records is still exact for the names it resolves, a package name above all, and a constant the file declares.
func (source launchSource) typeChecked(importer launchImporter) *types.Info {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	configuration := types.Config{Importer: importer, FakeImportC: true, Error: func(error) {
		// Each error is one the comment above expects, and the next goes on being read.
	}}
	// Ignored: Error takes every error, so Check goes on to the file's end, and the first error it returns is one of
	// the unresolved names the comment above expects.
	_, _ = configuration.Check(source.file.Name.Name, source.fileSet, []*ast.File{source.file}, info)
	return info
}
