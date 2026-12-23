package lower

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"sync"
	"weak"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/load"
)

// tagFixed is the fixed-tag proof (#db79g62, engine 1's A, Adamic's rulings of Nov 29 and 30). A tag field is fixed
// when the program writes it nowhere outside a construction window: a write on `this` in a constructor, a function
// constructor or an allocator before `this` escapes. The scan fails closed on what it can't classify: a named
// assignment, `++`, `--` or `delete`; a computed write, Reflect.set or Object.defineProperty whose key may name the
// tag, unless a const for-in key is guarded off the tag by the loop body's first statement; Object.assign or a spread
// into an existing object; Object.setPrototypeOf; Error.captureStackTrace on a possibly tagged first argument; a call
// through any, unknown or Function; and unknown reach.
//
// Its premises:
//   - A call through a function value counts as non-writing only while no writing builtin is ever used as a value in
//     the program. A function handed in from outside is under the public .d.ts, whose tag is readonly.
//   - The premise is per tag type: a write counts against an enum's tags only where an allocation whose tag belongs to
//     that enum can reach the receiver.
//   - An exported declaration marked `@internal` has only the program's callers (internalExportsHaveProgramCallers).
//   - A named host effect axiom (hostBindingNonWritingCalls).
//   - A derived class's field initializer or parameter property isn't counted, since `this` can't leave a base
//     constructor before it runs (Adamic.md#classes.this-escape-in-constructor).

type tagFixedStop struct {
	node      *ast.Node
	reason    string
	producers []tagScanProducer
}

type tagFixedReachResult struct {
	reason    string
	producers []tagScanProducer
}

type tagFixedKey struct {
	program weak.Pointer[load.Program]
	checker *checker.Checker
}

type tagFixedQuestion struct {
	field   string
	tagType *checker.Type
}

// The checker and its file graph belong to a loaded program. Keep one index
// for that pair even when the lowering is fresh, a speculative copy or an
// independently lowered census unit. The index does not retain load.Program.
// Its cleanup drops the checker and the source nodes when the program dies.
type tagFixedIndex struct {
	mutex    sync.Mutex
	scan     *tagWriteScanner
	carriers []*ast.Node
	effects  []*ast.Node
	answers  map[tagFixedQuestion][]tagFixedStop
}

// tagFixedPrograms is the per-program cache, kept outside the lowering's own state. Its answers depend only on the
// program's AST and checker, so fresh lowerings, speculative copies and census units all share it. The weak program key
// does not keep the loaded program alive, and the cleanup removes its entry and releases the indexed checker and nodes.
var tagFixedPrograms sync.Map // tagFixedKey to *tagFixedIndex

// tagFixedTraceOutput is where ADAMIC_TAG_FIXED_TRACE prints, for whoever set the variable to read.
var tagFixedTraceOutput io.Writer = os.Stderr

// tagFixedInternalTag is a real JSDoc `@internal` tag, at the comment's opening or at the start of one of its lines.
var tagFixedInternalTag = regexp.MustCompile(`(?m)(?:^/\*\*[ \t]*|^[ \t]*\*[ \t]*)@internal(?:[ \t\r\n]|\*/)`)

func (lowering *lowering) fixedTagIndex() *tagFixedIndex {
	key := tagFixedKey{weak.Make(lowering.program), lowering.checker}
	found, loaded := tagFixedPrograms.LoadOrStore(key, &tagFixedIndex{})
	if !loaded {
		runtime.AddCleanup(lowering.program, func(key tagFixedKey) { tagFixedPrograms.Delete(key) }, key)
	}
	index, isIndex := found.(*tagFixedIndex)
	if !isIndex {
		// Invariant: fixedTagIndex is tagFixedPrograms' only writer, and it stores a *tagFixedIndex.
		panic(fmt.Sprintf("tagFixedPrograms holds a %T", found))
	}
	index.mutex.Lock()
	defer index.mutex.Unlock()
	if index.scan == nil {
		scan := &tagWriteScanner{
			checker: lowering.checker,
			files:   map[*ast.SourceFile]bool{},
			newOnly: tagScanNewOnlyFunctions(lowering.program, lowering.checker),
		}
		for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
			scan.files[file] = true
			tagScanWalk(file.AsNode(), func(node *ast.Node) {
				switch node.Kind {
				case ast.KindInterfaceDeclaration,
					ast.KindClassDeclaration,
					ast.KindClassExpression,
					ast.KindTypeAliasDeclaration,
					ast.KindTypeLiteral,
					ast.KindObjectLiteralExpression:
					index.carriers = append(index.carriers, node)
				case ast.KindNewExpression:
					index.carriers = append(index.carriers, node)
					if !file.IsDeclarationFile {
						index.effects = append(index.effects, node)
					}
				case ast.KindBinaryExpression,
					ast.KindPrefixUnaryExpression,
					ast.KindPostfixUnaryExpression,
					ast.KindDeleteExpression,
					ast.KindForInStatement,
					ast.KindForOfStatement,
					ast.KindCallExpression:
					if !file.IsDeclarationFile {
						index.effects = append(index.effects, node)
					}
				}
				scan.findWritingBuiltinUse(node)
			})
		}
		scan.reach = newTagScanReach(scan)
		index.scan = scan
		index.answers = map[tagFixedQuestion][]tagFixedStop{}
	}
	runtime.KeepAlive(lowering.program)
	return index
}

// tagScanNewOnlyFunctions asks closedKindNewOnlyFunctions of a lowering of its own: the program's active lowering need
// not have reached any constructor analysis, and the index outlives it.
func tagScanNewOnlyFunctions(program *load.Program, typeChecker *checker.Checker) map[*ast.Symbol]bool {
	constructors := &lowering{program: program, checker: typeChecker}
	return constructors.closedKindNewOnlyFunctions()
}

func (lowering *lowering) tagFixed(field string, tagType *checker.Type) bool {
	return len(lowering.tagFixedStops(field, tagType)) == 0
}

func (lowering *lowering) tagFixedStops(field string, tagType *checker.Type) []tagFixedStop {
	index := lowering.fixedTagIndex()
	index.mutex.Lock()
	defer index.mutex.Unlock()
	key := tagFixedQuestion{field, tagType}
	if stops, found := index.answers[key]; found {
		return stops
	}
	scan := *index.scan
	scan.tag, scan.tagType = field, tagType
	scan.carriers = map[*checker.Type]*checker.Type{}
	scan.receiverCache = map[*checker.Type]bool{}
	scan.reachCache = map[*ast.Node]tagFixedReachResult{}
	reach := *scan.reach
	reach.scan = &scan
	scan.reach = &reach
	for _, node := range index.carriers {
		scan.collectCarrier(node)
	}
	for _, node := range reach.dynamic {
		scan.stops = append(scan.stops, tagFixedStop{node: node, reason: "dynamic scope can write the tag"})
	}
	for _, node := range index.effects {
		scan.visit(node)
	}
	index.answers[key] = scan.stops
	if os.Getenv("ADAMIC_TAG_FIXED_TRACE") != "" {
		for _, stop := range scan.stops {
			// Ignored: a trace for a person to read, and a failed write loses only the trace
			fmt.Fprintf(tagFixedTraceOutput, "TAGFIXED %s %s %s\n", scan.location(stop.node), field, stop.reason)
			for _, producer := range stop.producers {
				text := []rune(scan.nodeText(producer.node))
				// Ignored: a trace for a person to read, and a failed write loses only the trace
				fmt.Fprintf(tagFixedTraceOutput, "  producer=%s %q why=%s\n",
					scan.location(producer.node), string(text[:min(80, len(text))]), producer.why)
			}
		}
	}
	return scan.stops
}

// Adamic's premise (#db79g62) is that the public .d.ts is the contract.
// stripInternal removes these declarations. Outside callers reaching one by
// the runtime ts namespace are off that contract. A program value use still
// escapes, and arguments still makes the parameters unknown.
func internalExportsHaveProgramCallers(declaration *ast.Node) bool {
	file := ast.GetSourceFileOfNode(declaration)
	if file == nil {
		return false
	}
	// Read the same leading comment ranges as stripInternal. Require a real
	// JSDoc tag there rather than accepting a word in prose or an inner tag.
	factory := ast.NewNodeFactory(ast.NodeFactoryHooks{})
	for comment := range scanner.GetLeadingCommentRanges(factory, file.Text(), declaration.Pos()) {
		if tagFixedInternalTag.MatchString(file.Text()[comment.Pos():comment.End()]) {
			return true
		}
	}
	return false
}

// tagFixedHasOutsideCallers is whether code outside the program can call owner: a public export, or a global of a
// script.
func tagFixedHasOutsideCallers(owner *ast.Node) bool {
	return ast.HasSyntacticModifier(owner, ast.ModifierFlagsExport|ast.ModifierFlagsDefault) &&
		!internalExportsHaveProgramCallers(owner) ||
		owner.Parent.Kind == ast.KindSourceFile && !ast.IsExternalModule(ast.GetSourceFileOfNode(owner))
}
