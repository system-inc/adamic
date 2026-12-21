package reads_lines

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Class is which runs of its package's tests make a // Reads comment's read, as the comment's place in the package's
// code says: what reaches the declaration it sits in. A unit that declares a compiler keys the compiler's reads lines
// because a run of the compiler could make those reads, and a product test is the cautious stand-in for such a run, so
// a line whose every comment is Guard writes a guard-only line beside it (GuardOnlyWord), which the unit key reads as
// the compiler's own unit's read and no consumer's.
type Class string

const (
	// Guard is a comment only tests that make no product reach: one in a test function not named TestProduct_, or in
	// a declaration only such tests reach.
	Guard Class = "Guard"
	// Product is a comment a run that makes a product reaches: one in or reached from a TestProduct_ test, TestMain, an
	// init function or a package-level var's initializer, the last three running in every test binary.
	Product Class = "Product"
	// NonTest is a comment in a file that isn't a _test.go file, code any run of the package can reach.
	NonTest Class = "NonTest"
	// Unknown is a comment the AST can't place: in a directory one of whose Go files doesn't parse or one of whose
	// test files links a name by //go:linkname, in no declaration, in a declaration nothing reaches, or in a test file
	// whose directory isn't the package the comment's line is written for.
	Unknown Class = "Unknown"
)

// productPrefix is the name prefix of a product test, as the gate's runs split them: go test -run '^TestProduct_'
// runs the products and -skip '^TestProduct_' everything else.
const productPrefix = "TestProduct_"

// rootKind is what kind of run starts at a declaration: none, a test that makes no product, or one that does.
type rootKind int

const (
	notRoot rootKind = iota
	guardRoot
	productRoot
)

// declarationNode is one node of a directory's reference graph: a top-level function or method, one type, var or
// const spec, or the initializer of a var spec, with its span in its file, the doc comment included, and every
// identifier written in it. A node reaches every declaration any of those identifiers names.
type declarationNode struct {
	start      token.Pos
	end        token.Pos
	references map[string]bool
	root       rootKind
	// initializer says the node is a var spec's initializer, the code that runs when the test binary starts.
	initializer bool
}

// declarationGroup is one top-level declaration of a file, its span and its nodes: one for a function, one a spec for
// a type, var or const declaration (and one for each var spec's initializer), none for an import.
type declarationGroup struct {
	start token.Pos
	end   token.Pos
	nodes []*declarationNode
}

// referenceGraph is the reference graph of one directory's Go files, every file of it read, so a test file and the
// files of its package's _test package are one graph. It is a reference graph rather than a call graph: a node reaches
// a declaration when any identifier in it names one, so a function in a table, a callback, a method value and an
// interface method each count as reached, and a method is reached by any selector of its name and by any reference to
// its receiver's type. Each extra edge can only make a comment Product, which keeps its line joined.
type referenceGraph struct {
	files  *token.FileSet
	parsed map[string]*ast.File
	groups map[string][]declarationGroup
	nodes  []*declarationNode
	byName map[string][]*declarationNode
	// unplaced says the AST can't place the directory's comments: a file that doesn't parse, or a test file that links
	// a name by //go:linkname, which can reach a test's code where no identifier names it. A non-test file's link
	// reaches no test code, which no other package's build holds.
	unplaced bool
	product  map[*declarationNode]bool
	guard    map[*declarationNode]bool
}

// methodsKey is the name a type's methods are held under in a graph's byName, one no identifier spells, so a reference
// to the type reaches every method of it, as an interface's dynamic call would.
func methodsKey(typeName string) string {
	return "methods of " + typeName
}

// newReferenceGraph is the graph of names, the Go files of one directory, repository-relative, read under root. A file
// that can't be read is the error; one that doesn't parse leaves the graph unplaced.
func newReferenceGraph(root string, names []string) (*referenceGraph, error) {
	graph := &referenceGraph{
		files:  token.NewFileSet(),
		parsed: map[string]*ast.File{},
		groups: map[string][]declarationGroup{},
		byName: map[string][]*declarationNode{},
	}
	for _, name := range names {
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return nil, readError
		}
		file, parseError := parser.ParseFile(
			graph.files,
			name,
			source,
			parser.ParseComments|parser.SkipObjectResolution,
		)
		if parseError != nil {
			graph.unplaced = true
			return graph, nil
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if strings.HasSuffix(name, "_test.go") && strings.HasPrefix(comment.Text, "//go:linkname") {
					graph.unplaced = true
					return graph, nil
				}
			}
		}
		graph.parsed[name] = file
		graph.add(name, file)
	}
	graph.product = graph.reach(productRoot)
	graph.guard = graph.reach(guardRoot)
	return graph, nil
}

// add is file's declarations in the graph: each a group, each function, method and spec a node named by its names, and
// each var spec's initializer a product root, since it runs when any test binary of the package starts.
func (graph *referenceGraph) add(name string, file *ast.File) {
	testFile := strings.HasSuffix(name, "_test.go")
	for _, declaration := range file.Decls {
		group := declarationGroup{start: declaration.Pos(), end: declaration.End()}
		switch declaration := declaration.(type) {
		case *ast.FuncDecl:
			group.start = spanStart(declaration.Doc, declaration.Pos())
			node := &declarationNode{start: group.start, end: declaration.End(), references: map[string]bool{}}
			identifiersIn(node.references, declaration.Type)
			if declaration.Body != nil {
				identifiersIn(node.references, declaration.Body)
			}
			if declaration.Recv != nil {
				if receiver := receiverTypeName(declaration.Recv); receiver != "" {
					graph.byName[methodsKey(receiver)] = append(graph.byName[methodsKey(receiver)], node)
				}
			} else {
				node.root = rootOf(declaration.Name.Name, testFile)
			}
			graph.byName[declaration.Name.Name] = append(graph.byName[declaration.Name.Name], node)
			group.nodes = append(group.nodes, node)
		case *ast.GenDecl:
			group.start = spanStart(declaration.Doc, declaration.Pos())
			for _, spec := range declaration.Specs {
				group.nodes = append(group.nodes, graph.addSpec(declaration, spec)...)
			}
		}
		graph.nodes = append(graph.nodes, group.nodes...)
		graph.groups[name] = append(graph.groups[name], group)
	}
}

// addSpec is the nodes of one spec of declaration: a type's, reaching its methods; a var's or const's, named by each of
// its names; and a var's initializer, a product root.
func (graph *referenceGraph) addSpec(declaration *ast.GenDecl, spec ast.Spec) []*declarationNode {
	start, end := spec.Pos(), spec.End()
	// A spec alone in an unparenthesized declaration owns the declaration's doc comment.
	if declaration.Lparen == token.NoPos {
		start = spanStart(declaration.Doc, declaration.Pos())
	}
	node := &declarationNode{references: map[string]bool{}}
	switch spec := spec.(type) {
	case *ast.TypeSpec:
		start = spanStart(spec.Doc, start)
		end = spanEnd(spec.Comment, end)
		if spec.TypeParams != nil {
			identifiersIn(node.references, spec.TypeParams)
		}
		identifiersIn(node.references, spec.Type)
		node.references[methodsKey(spec.Name.Name)] = true
		graph.byName[spec.Name.Name] = append(graph.byName[spec.Name.Name], node)
	case *ast.ValueSpec:
		start = spanStart(spec.Doc, start)
		end = spanEnd(spec.Comment, end)
		identifiersIn(node.references, spec.Type)
		for _, value := range spec.Values {
			identifiersIn(node.references, value)
		}
		for _, named := range spec.Names {
			graph.byName[named.Name] = append(graph.byName[named.Name], node)
		}
		if declaration.Tok == token.VAR && len(spec.Values) > 0 {
			initializer := &declarationNode{
				start:       spec.Values[0].Pos(),
				end:         spec.Values[len(spec.Values)-1].End(),
				references:  map[string]bool{},
				root:        productRoot,
				initializer: true,
			}
			for _, value := range spec.Values {
				identifiersIn(initializer.references, value)
			}
			node.start, node.end = start, end
			return []*declarationNode{node, initializer}
		}
	default:
		return nil
	}
	node.start, node.end = start, end
	return []*declarationNode{node}
}

// rootOf is the run a top-level function named name starts: TestMain and init run in every test binary, a product
// test makes a product, and another function go test runs from a _test.go file is a guard.
func rootOf(name string, testFile bool) rootKind {
	switch {
	case name == "init" || testFile && name == "TestMain":
		return productRoot
	case testFile && runsAs(name, productPrefix):
		return productRoot
	case testFile && (runsAs(name, "Test") || runsAs(name, "Benchmark") || runsAs(name, "Fuzz") ||
		runsAs(name, "Example")):
		return guardRoot
	}
	return notRoot
}

// runsAs says go test runs a function named name as one of prefix's, as the testing package's isTest decides: name is
// prefix, or prefix followed by a rune that isn't a lower-case letter.
func runsAs(name string, prefix string) bool {
	rest, found := strings.CutPrefix(name, prefix)
	if !found {
		return false
	}
	if rest == "" || strings.HasSuffix(prefix, "_") {
		return true
	}
	first, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(first)
}

// receiverTypeName is the name of a method's receiver's type, its pointer and type arguments taken off, or "" for a
// receiver the AST spells some other way.
func receiverTypeName(receiver *ast.FieldList) string {
	if len(receiver.List) == 0 {
		return ""
	}
	expression := receiver.List[0].Type
	for {
		switch spelled := expression.(type) {
		case *ast.StarExpr:
			expression = spelled.X
		case *ast.ParenExpr:
			expression = spelled.X
		case *ast.IndexExpr:
			expression = spelled.X
		case *ast.IndexListExpr:
			expression = spelled.X
		case *ast.Ident:
			return spelled.Name
		default:
			return ""
		}
	}
}

// identifiersIn adds every identifier written in node to references, a selector's name among them.
func identifiersIn(references map[string]bool, node ast.Node) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(each ast.Node) bool {
		if identifier, isIdentifier := each.(*ast.Ident); isIdentifier {
			references[identifier.Name] = true
		}
		return true
	})
}

// spanStart is where a declaration's span starts: at its doc comment when it has one, else at start.
func spanStart(doc *ast.CommentGroup, start token.Pos) token.Pos {
	if doc != nil && doc.Pos() < start {
		return doc.Pos()
	}
	return start
}

// spanEnd is where a spec's span ends: after its trailing comment when it has one, else at end.
func spanEnd(comment *ast.CommentGroup, end token.Pos) token.Pos {
	if comment != nil && comment.End() > end {
		return comment.End()
	}
	return end
}

// reach is every node a root of kind reaches, the roots themselves among them.
func (graph *referenceGraph) reach(kind rootKind) map[*declarationNode]bool {
	reached := map[*declarationNode]bool{}
	var queue []*declarationNode
	for _, node := range graph.nodes {
		if node.root == kind {
			reached[node] = true
			queue = append(queue, node)
		}
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for name := range node.references {
			for _, referenced := range graph.byName[name] {
				if !reached[referenced] {
					reached[referenced] = true
					queue = append(queue, referenced)
				}
			}
		}
	}
	return reached
}

// classAt is the class of the comment at offset, in bytes, in the file name: the class of the declaration whose span
// holds it. A comment in a var's initializer runs with it, Product; one in a declaration that holds several specs
// and in none of them is the class of them all, Product if any is, Unknown if any is, else Guard.
func (graph *referenceGraph) classAt(name string, offset int) Class {
	file := graph.parsed[name]
	if graph.unplaced || file == nil {
		return Unknown
	}
	tokens := graph.files.File(file.Pos())
	if tokens == nil || offset < 0 || offset > tokens.Size() {
		return Unknown
	}
	position := tokens.Pos(offset)
	for _, group := range graph.groups[name] {
		if position < group.start || position >= group.end {
			continue
		}
		var holding []*declarationNode
		for _, node := range group.nodes {
			if position >= node.start && position < node.end {
				if node.initializer {
					return Product
				}
				holding = append(holding, node)
			}
		}
		if len(holding) == 0 {
			holding = group.nodes
		}
		return graph.classOfNodes(holding)
	}
	return Unknown
}

// classOfNodes is the class of a comment that sits in every one of nodes: Product when a product root reaches any of
// them, Unknown when nothing reaches one of them or there are none, else Guard.
func (graph *referenceGraph) classOfNodes(nodes []*declarationNode) Class {
	if len(nodes) == 0 {
		return Unknown
	}
	class := Guard
	for _, node := range nodes {
		switch {
		case graph.product[node]:
			return Product
		case !graph.guard[node]:
			class = Unknown
		}
	}
	return class
}

// classifier classes the comments of one tree: each directory's graph is read the first time a comment of its asks.
type classifier struct {
	root    string
	goFiles map[string][]string
	graphs  map[string]*referenceGraph
}

// newClassifier is a classifier of the tree at root whose Go files, repository-relative and outside testdata, are
// names.
func newClassifier(root string, names []string) *classifier {
	held := &classifier{root: root, goFiles: map[string][]string{}, graphs: map[string]*referenceGraph{}}
	for _, name := range names {
		held.goFiles[path.Dir(name)] = append(held.goFiles[path.Dir(name)], name)
	}
	return held
}

// classOf is comment's class: NonTest outside a _test.go file, Unknown for a test file whose directory isn't the
// package its line is written for (a directory the gate builds none of, whose comments are its parent's), and else
// what its directory's graph says of the declaration it sits in.
func (held *classifier) classOf(comment Comment) (Class, error) {
	if !strings.HasSuffix(comment.File, "_test.go") {
		return NonTest, nil
	}
	directory := path.Dir(comment.File)
	if comment.Package != directory {
		return Unknown, nil
	}
	graph, built := held.graphs[directory]
	if !built {
		var graphError error
		if graph, graphError = newReferenceGraph(held.root, held.goFiles[directory]); graphError != nil {
			return "", graphError
		}
		held.graphs[directory] = graph
	}
	return graph.classAt(comment.File, comment.offset), nil
}
