package static_single_assignment_test

// cohere's side of Adamic's static_single_assignment slice (stage1/cohere/static_single_assignment in
// Adamic). Adamic's test overlays this file into cohere's static_single_assignment module, beside the
// module's own tests, and runs it with ADAMIC_PORT_REQUEST naming a request. It writes the cases the
// port reads: the ten functions the module's own tests built at cohere 5360753e, built here as those tests
// built them; functions generated from a seed; and the functions a request's graphs hold (React Compiler's
// own fixtures as cohere's high-level IR lowers them, exported by its TestExportGraphsForAdamic). Then it
// reads the cases back, as the port does, runs the module's passes on each, and writes what they made in
// the port's format (main.ts says what it is). A request's graphs are gzipped cases files or directories
// of *.txt cases files, read in the order given.
//
// The passes run here are cohere's, unchanged: this file only builds functions, adapts them, and prints.
// Every name it declares is its own, adamic before it, and it calls nothing cohere's test files declare,
// so the module's tests can name what they like beside it.

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	ssa "github.com/system-inc/cohere/modules/static_single_assignment"
)

// adamicPortRequest is what Adamic's test asks for.
type adamicPortRequest struct {
	Seed      int64    `json:"seed"`
	Generated int      `json:"generated"`
	Graphs    []string `json:"graphs"`
	Cases     string   `json:"cases"`
	Answers   string   `json:"answers"`
}

// Not parallel: writes the fixed output paths supplied by the environment request.
func TestAdamicPortCases(t *testing.T) {
	requestPath := os.Getenv("ADAMIC_PORT_REQUEST")
	if requestPath == "" {
		t.Skip("run by Adamic's static_single_assignment slice")
	}
	encoded, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatal(err)
	}
	var request adamicPortRequest
	if err := json.Unmarshal(encoded, &request); err != nil {
		t.Fatal(err)
	}

	var cases strings.Builder
	for _, function := range adamicModuleTestFunctions() {
		adamicWrite(&cases, function)
	}
	random := rand.New(rand.NewSource(request.Seed))
	for index := 0; index < request.Generated; index++ {
		adamicWrite(&cases, adamicGeneratedFunction(fmt.Sprintf("generated-%d", index), random))
	}
	for _, graphs := range request.Graphs {
		contents, err := adamicReadGraphs(graphs)
		if err != nil {
			t.Fatal(err)
		}
		cases.WriteString(contents)
	}
	if err := os.WriteFile(request.Cases, []byte(cases.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	functions, err := adamicParseCases(cases.String())
	if err != nil {
		t.Fatal(err)
	}
	var answers strings.Builder
	for _, function := range functions {
		adamicRun(&answers, function)
	}
	if err := os.WriteFile(request.Answers, []byte(answers.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// adamicReadGraphs is the cases in a gzipped file of them, or in every *.txt of a directory, in name order.
func adamicReadGraphs(path string) (string, error) {
	information, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !information.IsDir() {
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer file.Close()
		reader, err := gzip.NewReader(file)
		if err != nil {
			return "", err
		}
		contents, err := io.ReadAll(reader)
		return string(contents), err
	}
	names, err := filepath.Glob(filepath.Join(path, "*.txt"))
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	var contents strings.Builder
	for _, name := range names {
		file, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		contents.Write(file)
	}
	return contents.String(), nil
}

// The IR here is the module tests' IR with a terminal's places added, which cohere's high-level IR has
// and the tests' IR leaves out. Adamic's main.ts holds the same one.

type adamicPlace struct {
	id  ssa.IdentifierId
	tag string
}

type adamicInstruction struct {
	uses, defines []adamicPlace
	contextStore  bool
	result        ssa.IdentifierId
	order         ssa.EvaluationOrder
}

type adamicEdge struct {
	to   ssa.BlockId
	kind ssa.Edge
}

type adamicBlock struct {
	id                            ssa.BlockId
	instructions                  []*adamicInstruction
	edges                         []adamicEdge
	returns                       bool
	predecessors                  []ssa.BlockId
	phis                          []*ssa.Phi[adamicPlace]
	terminalUses, terminalDefines []adamicPlace
	terminalOrder                 ssa.EvaluationOrder
	placeholder                   bool
}

type adamicIdentifier struct {
	declaration ssa.DeclarationId
	name        string
}

type adamicFunction struct {
	name        string
	passes      string
	entry       ssa.BlockId
	bound       int
	blocks      []*adamicBlock
	table       map[ssa.BlockId]*adamicBlock
	identifiers []adamicIdentifier
	params      []adamicPlace
	returns     *adamicPlace
	contextual  map[ssa.DeclarationId]bool
}

func newAdamicFunction(name string) *adamicFunction {
	return &adamicFunction{name: name, table: map[ssa.BlockId]*adamicBlock{}, contextual: map[ssa.DeclarationId]bool{}}
}

type adamicGraph struct{}

func (adamicGraph) Entry(f *adamicFunction) ssa.BlockId { return f.entry }
func (adamicGraph) BlockBound(f *adamicFunction) int    { return f.bound }
func (adamicGraph) Block(f *adamicFunction, id ssa.BlockId) (*adamicBlock, bool) {
	block, ok := f.table[id]
	return block, ok
}
func (adamicGraph) Blocks(f *adamicFunction) []*adamicBlock            { return f.blocks }
func (adamicGraph) SetBlocks(f *adamicFunction, blocks []*adamicBlock) { f.blocks = blocks }
func (adamicGraph) Retain(f *adamicFunction, keep func(ssa.BlockId) bool) {
	for id := range f.table {
		if !keep(id) {
			delete(f.table, id)
		}
	}
}
func (adamicGraph) Placeholder(f *adamicFunction, block *adamicBlock) *adamicBlock {
	placeholder := &adamicBlock{id: block.id, placeholder: true,
		predecessors: append([]ssa.BlockId(nil), block.predecessors...)}
	f.table[block.id] = placeholder
	return placeholder
}
func (adamicGraph) Id(block *adamicBlock) ssa.BlockId             { return block.id }
func (adamicGraph) Predecessors(block *adamicBlock) []ssa.BlockId { return block.predecessors }
func (adamicGraph) SetPredecessors(block *adamicBlock, predecessors []ssa.BlockId) {
	block.predecessors = predecessors
}
func (adamicGraph) Phis(block *adamicBlock) []*ssa.Phi[adamicPlace]          { return block.phis }
func (adamicGraph) SetPhis(block *adamicBlock, phis []*ssa.Phi[adamicPlace]) { block.phis = phis }
func (adamicGraph) EachEdge(block *adamicBlock, visit func(ssa.BlockId, ssa.Edge)) {
	for _, edge := range block.edges {
		visit(edge.to, edge.kind)
	}
}
func (adamicGraph) EndsInReturn(block *adamicBlock) bool { return block.returns }

// ThrowsAtLastInstruction is no: an Exceptional edge carries its block's final answer, as every edge did in cohere
// before the answer was asked, so the oracle answers what the port reproduces.
func (adamicGraph) ThrowsAtLastInstruction(f *adamicFunction, block *adamicBlock) bool { return false }
func (adamicGraph) InstructionCount(f *adamicFunction, block *adamicBlock) int {
	return len(block.instructions)
}
func (adamicGraph) EachInstructionPlace(f *adamicFunction, block *adamicBlock, index int,
	visit func(*adamicPlace, ssa.Role)) {
	instruction := block.instructions[index]
	for i := range instruction.uses {
		visit(&instruction.uses[i], ssa.Use)
	}
	for i := range instruction.defines {
		visit(&instruction.defines[i], ssa.Define)
	}
}
func (adamicGraph) IsContextStore(f *adamicFunction, block *adamicBlock, index int) bool {
	return block.instructions[index].contextStore
}
func (adamicGraph) ContextStoreDefines(f *adamicFunction, block *adamicBlock, index int, place adamicPlace) bool {
	return place.id == block.instructions[index].result
}
func (adamicGraph) SetInstructionOrder(f *adamicFunction, block *adamicBlock, index int, order ssa.EvaluationOrder) {
	block.instructions[index].order = order
}
func (adamicGraph) EachTerminalPlace(block *adamicBlock, visit func(*adamicPlace, ssa.Role)) {
	for i := range block.terminalUses {
		visit(&block.terminalUses[i], ssa.Use)
	}
	for i := range block.terminalDefines {
		visit(&block.terminalDefines[i], ssa.Define)
	}
}
func (adamicGraph) SetTerminalOrder(block *adamicBlock, order ssa.EvaluationOrder) {
	block.terminalOrder = order
}
func (adamicGraph) Parameters(f *adamicFunction) []adamicPlace { return f.params }
func (adamicGraph) Returns(f *adamicFunction) *adamicPlace     { return f.returns }
func (adamicGraph) Declaration(f *adamicFunction, id ssa.IdentifierId) ssa.DeclarationId {
	return f.identifiers[id].declaration
}
func (adamicGraph) Contextual(f *adamicFunction, declaration ssa.DeclarationId) bool {
	return f.contextual[declaration]
}
func (adamicGraph) Mint(f *adamicFunction, original ssa.IdentifierId) ssa.IdentifierId {
	id := ssa.IdentifierId(len(f.identifiers))
	f.identifiers = append(f.identifiers, f.identifiers[original])
	return id
}
func (adamicGraph) Named(f *adamicFunction, id ssa.IdentifierId) bool {
	return f.identifiers[id].name != ""
}
func (adamicGraph) PlaceString(f *adamicFunction, id ssa.IdentifierId) string {
	return fmt.Sprintf("%s$%d", f.identifiers[id].name, id)
}
func (adamicGraph) IdentifierOf(place adamicPlace) ssa.IdentifierId { return place.id }
func (adamicGraph) WithIdentifier(place adamicPlace, id ssa.IdentifierId) adamicPlace {
	place.id = id
	return place
}

// adamicRun runs the passes a function names, as main.ts's run does, and prints what they made.
func adamicRun(out *strings.Builder, f *adamicFunction) {
	graph := adamicGraph{}
	ssa.ReversePostorder(graph, f)
	ssa.MarkPredecessors(graph, f)
	ssa.MarkEvaluationOrder(graph, f)
	if f.passes == "construct" {
		ssa.Construct(graph, f)
	}

	line := func(format string, arguments ...any) {
		fmt.Fprintf(out, format, arguments...)
		out.WriteByte('\n')
	}
	line("function %s", f.name)
	var order []string
	for _, block := range f.blocks {
		order = append(order, strconv.Itoa(int(block.id)))
	}
	line("order %s", strings.Join(order, " "))
	for _, block := range f.blocks {
		placeholder := "-"
		if block.placeholder {
			placeholder = "placeholder"
		}
		var predecessors []string
		for _, id := range block.predecessors {
			predecessors = append(predecessors, strconv.Itoa(int(id)))
		}
		returns := "0"
		if block.returns {
			returns = "1"
		}
		line("block %d %s predecessors=%s terminal=%d return=%s", block.id, placeholder, strings.Join(predecessors, ","), block.terminalOrder, returns)
		for _, phi := range block.phis {
			var operands strings.Builder
			for _, operand := range phi.Operands {
				fmt.Fprintf(&operands, " %d=%s", operand.Predecessor, adamicPlaceText(operand.Place))
			}
			line("phi %s%s", adamicPlaceText(phi.Place), operands.String())
		}
		for _, instruction := range block.instructions {
			context := "-"
			if instruction.contextStore {
				context = "context"
			}
			line("instruction %d %s uses=%s defines=%s", instruction.order, context, adamicPlacesText(instruction.uses), adamicPlacesText(instruction.defines))
		}
		line("terminal uses=%s defines=%s", adamicPlacesText(block.terminalUses), adamicPlacesText(block.terminalDefines))
	}
	line("params %s", adamicPlacesText(f.params))
	if f.returns == nil {
		line("returns -")
	} else {
		line("returns %s", adamicPlaceText(*f.returns))
	}
	var found []string
	for id := 0; id < f.bound; id++ {
		if _, ok := f.table[ssa.BlockId(id)]; ok {
			found = append(found, strconv.Itoa(id))
		}
	}
	line("table %s", strings.Join(found, " "))
	line("identifiers %d", len(f.identifiers))
	kinds := map[ssa.StaticSingleAssignmentViolationKind]string{ssa.StaticSingleAssignmentViolationMultipleDefinitions: "MultipleDefinitions", ssa.StaticSingleAssignmentViolationUseNotDominated: "UseNotDominated"}
	for _, violation := range ssa.VerifyStaticSingleAssignment(graph, f) {
		line("violation %s %d %d %s", kinds[violation.Kind], violation.Identifier, violation.Block, violation.Detail)
	}
	stats := ssa.CollectStaticSingleAssignmentStatistics(graph, f)
	line("stats %d %d %d", stats.Phis, stats.NamedValues, stats.Uses)
	dominance := ssa.ComputeDominance(graph, f)
	for _, block := range f.blocks {
		var dominators []string
		for _, candidate := range f.blocks {
			if dominance.Dominates(candidate.id, block.id) {
				dominators = append(dominators, strconv.Itoa(int(candidate.id)))
			}
		}
		line("dominators %d=%s", block.id, strings.Join(dominators, ","))
	}
}

func adamicPlaceText(place adamicPlace) string {
	tag := place.tag
	if tag == "" {
		tag = "-"
	}
	return fmt.Sprintf("%d:%s", place.id, tag)
}

func adamicPlacesText(places []adamicPlace) string {
	texts := make([]string, 0, len(places))
	for _, place := range places {
		texts = append(texts, adamicPlaceText(place))
	}
	return strings.Join(texts, ",")
}

// adamicWrite writes a function as cases records, the format main.ts reads.
func adamicWrite(out *strings.Builder, f *adamicFunction) {
	text := func(value string) string {
		if value == "" {
			return "-"
		}
		return value
	}
	fmt.Fprintf(out, "function %s\nentry %d\nbound %d\n", f.name, f.entry, f.bound)
	for _, identifier := range f.identifiers {
		fmt.Fprintf(out, "identifier %d %s\n", identifier.declaration, text(identifier.name))
	}
	var contextual []int
	for declaration, is := range f.contextual {
		if is {
			contextual = append(contextual, int(declaration))
		}
	}
	sort.Ints(contextual)
	for _, declaration := range contextual {
		fmt.Fprintf(out, "contextual %d\n", declaration)
	}
	for _, param := range f.params {
		fmt.Fprintf(out, "param %d %s\n", param.id, text(param.tag))
	}
	if f.returns != nil {
		fmt.Fprintf(out, "returns %d %s\n", f.returns.id, text(f.returns.tag))
	}
	for _, block := range f.blocks {
		fmt.Fprintf(out, "block %d\n", block.id)
		if block.returns {
			out.WriteString("return\n")
		}
		for _, edge := range block.edges {
			fmt.Fprintf(out, "edge %d %s\n", edge.to, adamicEdgeKinds[edge.kind])
		}
		for _, instruction := range block.instructions {
			fmt.Fprintf(out, "instruction %d\n", instruction.result)
			if instruction.contextStore {
				out.WriteString("context\n")
			}
			for _, use := range instruction.uses {
				fmt.Fprintf(out, "use %d %s\n", use.id, text(use.tag))
			}
			for _, define := range instruction.defines {
				fmt.Fprintf(out, "define %d %s\n", define.id, text(define.tag))
			}
		}
		for _, use := range block.terminalUses {
			fmt.Fprintf(out, "terminal-use %d %s\n", use.id, text(use.tag))
		}
		for _, define := range block.terminalDefines {
			fmt.Fprintf(out, "terminal-define %d %s\n", define.id, text(define.tag))
		}
	}
	fmt.Fprintf(out, "passes %s\n", f.passes)
}

var adamicEdgeKinds = map[ssa.Edge]string{ssa.Real: "Real", ssa.Fallthrough: "Fallthrough", ssa.Exceptional: "Exceptional"}

// adamicParseCases reads cases records back into functions, as main.ts reads them.
func adamicParseCases(cases string) ([]*adamicFunction, error) {
	var functions []*adamicFunction
	var current *adamicFunction
	var block *adamicBlock
	var instruction *adamicInstruction
	for _, line := range strings.Split(cases, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, " ")
		number := func(index int) int {
			if index >= len(fields) {
				panic("a record without field " + strconv.Itoa(index) + ": " + line)
			}
			value, err := strconv.Atoi(fields[index])
			if err != nil {
				panic(line)
			}
			return value
		}
		text := func(index int) string {
			if index >= len(fields) {
				panic("a record without field " + strconv.Itoa(index) + ": " + line)
			}
			if fields[index] == "-" {
				return ""
			}
			return fields[index]
		}
		place := func() adamicPlace { return adamicPlace{id: ssa.IdentifierId(number(1)), tag: text(2)} }
		switch fields[0] {
		case "function":
			current = newAdamicFunction(text(1))
			block, instruction = nil, nil
		case "entry":
			current.entry = ssa.BlockId(number(1))
		case "bound":
			current.bound = number(1)
		case "identifier":
			current.identifiers = append(current.identifiers, adamicIdentifier{declaration: ssa.DeclarationId(number(1)), name: text(2)})
		case "contextual":
			current.contextual[ssa.DeclarationId(number(1))] = true
		case "param":
			current.params = append(current.params, place())
		case "returns":
			returns := place()
			current.returns = &returns
		case "block":
			block = &adamicBlock{id: ssa.BlockId(number(1))}
			current.blocks = append(current.blocks, block)
			current.table[block.id] = block
			instruction = nil
		case "return":
			block.returns = true
		case "edge":
			kind := -1
			for edge, name := range adamicEdgeKinds {
				if name == fields[2] {
					kind = int(edge)
				}
			}
			if kind < 0 {
				return nil, fmt.Errorf("an unknown edge kind: %s", line)
			}
			block.edges = append(block.edges, adamicEdge{to: ssa.BlockId(number(1)), kind: ssa.Edge(kind)})
		case "instruction":
			instruction = &adamicInstruction{result: ssa.IdentifierId(number(1))}
			block.instructions = append(block.instructions, instruction)
		case "context":
			instruction.contextStore = true
		case "use":
			instruction.uses = append(instruction.uses, place())
		case "define":
			instruction.defines = append(instruction.defines, place())
		case "terminal-use":
			block.terminalUses = append(block.terminalUses, place())
		case "terminal-define":
			block.terminalDefines = append(block.terminalDefines, place())
		case "passes":
			current.passes = text(1)
			functions = append(functions, current)
			current = nil
		default:
			return nil, fmt.Errorf("an unknown record: %s", line)
		}
	}
	return functions, nil
}

// adamicModuleBuilder builds a function as cohere 5360753e's module tests built theirs, with
// newTestFunction, block, value, define and use (test_function_test.go and static_single_assignment_test.go
// there): block ids from 1, identifier 0 no variable's, a declaration for each variable name in the order
// it is first named, and a new value of it for every store and every read. The function's bound is the
// next block id, which is what the tests' BlockBound answered.
type adamicModuleBuilder struct {
	function  *adamicFunction
	next      ssa.BlockId
	variables map[string]ssa.DeclarationId
}

func newAdamicModuleBuilder(name string, passes string) *adamicModuleBuilder {
	builder := &adamicModuleBuilder{function: newAdamicFunction(name), next: 1, variables: map[string]ssa.DeclarationId{}}
	builder.function.passes = passes
	// Identifier 0 is never a variable's, as in both real IRs.
	builder.function.identifiers = append(builder.function.identifiers, adamicIdentifier{})
	return builder
}

func (builder *adamicModuleBuilder) block() *adamicBlock {
	block := &adamicBlock{id: builder.next}
	builder.next++
	builder.function.blocks = append(builder.function.blocks, block)
	builder.function.table[block.id] = block
	return block
}

// value mints a new pre-assignment value of a variable, as lowering mints one per store and per read.
func (builder *adamicModuleBuilder) value(name string) adamicPlace {
	declaration, ok := builder.variables[name]
	if !ok {
		declaration = ssa.DeclarationId(len(builder.variables) + 1)
		builder.variables[name] = declaration
	}
	id := ssa.IdentifierId(len(builder.function.identifiers))
	builder.function.identifiers = append(builder.function.identifiers, adamicIdentifier{declaration: declaration, name: name})
	return adamicPlace{id: id, tag: name}
}

// define appends an instruction that stores a new value of the variable name.
func (builder *adamicModuleBuilder) define(block *adamicBlock, name string) *adamicInstruction {
	instruction := &adamicInstruction{defines: []adamicPlace{builder.value(name)}}
	block.instructions = append(block.instructions, instruction)
	return instruction
}

// use appends an instruction that reads the variable name.
func (builder *adamicModuleBuilder) use(block *adamicBlock, name string) *adamicInstruction {
	instruction := &adamicInstruction{uses: []adamicPlace{builder.value(name)}}
	block.instructions = append(block.instructions, instruction)
	return instruction
}

// built is the function, bounded by the next block id.
func (builder *adamicModuleBuilder) built() *adamicFunction {
	builder.function.bound = int(builder.next)
	return builder.function
}

// adamicGoTo adds a real edge from one block to each of the others, as the tests' goTo did.
func adamicGoTo(from *adamicBlock, to ...*adamicBlock) {
	for _, block := range to {
		from.edges = append(from.edges, adamicEdge{to: block.id, kind: ssa.Real})
	}
}

// adamicModuleTestFunctions builds each function cohere 5360753e's static_single_assignment_test.go built,
// line for line as each test did, before its passes, named for the test, with the passes it ran (construct
// is finalize, then construction).
func adamicModuleTestFunctions() []*adamicFunction {
	var functions []*adamicFunction

	{ // TestDiamondPlacesOnePhiAtTheJoin
		f := newAdamicModuleBuilder("diamond-places-one-phi-at-the-join", "construct")
		entry, left, right, join := f.block(), f.block(), f.block(), f.block()
		f.function.entry = entry.id
		f.define(entry, "x")
		f.define(left, "x")
		f.use(join, "x")
		adamicGoTo(entry, left, right)
		adamicGoTo(left, join)
		adamicGoTo(right, join)
		functions = append(functions, f.built())
	}
	{ // TestLoopPhiTakesTheBackEdge
		f := newAdamicModuleBuilder("loop-phi-takes-the-back-edge", "construct")
		entry, header, body, exit := f.block(), f.block(), f.block(), f.block()
		f.function.entry = entry.id
		f.define(entry, "i")
		f.use(header, "i")
		f.define(body, "i")
		f.use(exit, "i")
		adamicGoTo(entry, header)
		adamicGoTo(header, body, exit)
		adamicGoTo(body, header)
		functions = append(functions, f.built())
	}
	{ // TestLoopThatNeverWritesLeavesNoPhi
		f := newAdamicModuleBuilder("loop-that-never-writes-leaves-no-phi", "construct")
		entry, header, body, exit := f.block(), f.block(), f.block(), f.block()
		f.function.entry = entry.id
		f.define(entry, "i")
		f.use(header, "i")
		f.use(body, "i")
		adamicGoTo(entry, header)
		adamicGoTo(header, body, exit)
		adamicGoTo(body, header)
		functions = append(functions, f.built())
	}
	{ // TestUnreachableBlockIsDropped
		f := newAdamicModuleBuilder("unreachable-block-is-dropped", "finalize")
		entry, exit, orphan := f.block(), f.block(), f.block()
		f.function.entry = entry.id
		adamicGoTo(entry, exit)
		adamicGoTo(orphan, exit)
		functions = append(functions, f.built())
	}
	{ // TestFallthroughNothingReachesBecomesAPlaceholder
		f := newAdamicModuleBuilder("fallthrough-nothing-reaches-becomes-a-placeholder", "finalize")
		entry, body, continuation := f.block(), f.block(), f.block()
		f.function.entry = entry.id
		entry.edges = []adamicEdge{{to: continuation.id, kind: ssa.Fallthrough}, {to: body.id, kind: ssa.Real}}
		body.returns = true
		functions = append(functions, f.built())
	}
	{ // TestContextStoreReusesItsDefinition
		f := newAdamicModuleBuilder("context-store-reuses-its-definition", "construct")
		entry := f.block()
		f.function.entry = entry.id
		first := f.define(entry, "n")
		first.contextStore = true
		f.function.contextual[f.variables["n"]] = true
		second := f.define(entry, "n")
		second.contextStore = true
		functions = append(functions, f.built())
	}
	{ // TestExceptionalEdgeIsAnEdge
		f := newAdamicModuleBuilder("exceptional-edge-is-an-edge", "construct")
		entry, next, handler := f.block(), f.block(), f.block()
		f.function.entry = entry.id
		f.define(entry, "x")
		f.define(entry, "x")
		f.use(handler, "x")
		entry.edges = []adamicEdge{{to: next.id, kind: ssa.Real}, {to: handler.id, kind: ssa.Exceptional}}
		functions = append(functions, f.built())
	}
	{ // TestEvaluationOrderFollowsTheSlice
		f := newAdamicModuleBuilder("evaluation-order-follows-the-slice", "finalize")
		entry, exit := f.block(), f.block()
		f.function.entry = entry.id
		f.define(entry, "a")
		f.use(exit, "a")
		adamicGoTo(entry, exit)
		functions = append(functions, f.built())
	}
	{ // TestVerifierCatchesAnUndominatedUse
		f := newAdamicModuleBuilder("verifier-catches-an-undominated-use", "finalize")
		entry, left, right := f.block(), f.block(), f.block()
		f.function.entry = entry.id
		write := f.define(left, "x")
		read := f.use(right, "x")
		read.uses[0].id = write.defines[0].id
		adamicGoTo(entry, left, right)
		functions = append(functions, f.built())
	}
	{ // TestDominanceIsTheEntrysAndTheJoins
		f := newAdamicModuleBuilder("dominance-is-the-entrys-and-the-joins", "finalize")
		entry, left, right, join := f.block(), f.block(), f.block(), f.block()
		f.function.entry = entry.id
		adamicGoTo(entry, left, right)
		adamicGoTo(left, join)
		adamicGoTo(right, join)
		functions = append(functions, f.built())
	}
	return functions
}

// adamicGeneratedFunction makes a function of the shapes the passes meet, from the random source: diamonds,
// loops and self loops, unreachable blocks, structural fallthroughs, exceptional edges, edges to blocks
// that aren't there, block ids with gaps, parameters, a returns place, captured bindings written by
// context stores, terminals with places, and places naming a value directly (a temporary read where its
// definition may not dominate, or defined a second time, which the verifier has to judge).
func adamicGeneratedFunction(name string, random *rand.Rand) *adamicFunction {
	f := newAdamicFunction(name)
	f.passes = "construct"
	if random.Intn(7) == 0 {
		f.passes = "finalize"
	}
	f.identifiers = append(f.identifiers, adamicIdentifier{})

	variableNames := []string{"a", "b", "c", "d"}[:1+random.Intn(4)]
	declarations := map[string]ssa.DeclarationId{}
	nextDeclaration := ssa.DeclarationId(1)
	for _, variable := range variableNames {
		declarations[variable] = nextDeclaration
		if random.Intn(5) == 0 {
			f.contextual[nextDeclaration] = true
		}
		nextDeclaration++
	}
	value := func(variable string) adamicPlace {
		id := ssa.IdentifierId(len(f.identifiers))
		f.identifiers = append(f.identifiers, adamicIdentifier{declaration: declarations[variable], name: variable})
		return adamicPlace{id: id, tag: variable}
	}
	// A temporary is a value of a binding of its own, with no name.
	var temporaries []ssa.IdentifierId
	temporary := func() adamicPlace {
		id := ssa.IdentifierId(len(f.identifiers))
		f.identifiers = append(f.identifiers, adamicIdentifier{declaration: nextDeclaration})
		nextDeclaration++
		temporaries = append(temporaries, id)
		return adamicPlace{id: id, tag: "t"}
	}
	pick := func() string { return variableNames[random.Intn(len(variableNames))] }

	for count := random.Intn(3); count > 0; count-- {
		f.params = append(f.params, value(pick()))
	}
	hasReturns := random.Intn(2) == 0
	if hasReturns {
		declarations["result"] = nextDeclaration
		nextDeclaration++
		returns := value("result")
		f.returns = &returns
	}

	blockCount := 1 + random.Intn(10)
	var ids []ssa.BlockId
	next := ssa.BlockId(1)
	for index := 0; index < blockCount; index++ {
		if random.Intn(6) == 0 {
			next++
		}
		ids = append(ids, next)
		next++
	}
	f.bound = int(next) + random.Intn(2)
	f.entry = ids[0]
	if random.Intn(15) == 0 {
		f.entry = ids[random.Intn(len(ids))]
	}
	// No edge enters the entry, in either real IR, and the passes rely on it: a lookup that walks a
	// cycle of single-predecessor blocks through an entry with predecessors never ends, in Go's
	// valueAt as in the port's.
	target := func() ssa.BlockId {
		for {
			var id ssa.BlockId
			switch random.Intn(30) {
			case 0:
				id = ssa.BlockId(f.bound + 2)
			case 1:
				id = ssa.BlockId(random.Intn(f.bound))
			default:
				id = ids[random.Intn(len(ids))]
			}
			if id != f.entry {
				return id
			}
		}
	}

	for _, id := range ids {
		block := &adamicBlock{id: id}
		f.blocks = append(f.blocks, block)
		f.table[id] = block

		for count := random.Intn(7); count > 0; count-- {
			instruction := &adamicInstruction{}
			switch random.Intn(9) {
			case 0, 1: // a store: x = ...
				instruction.defines = append(instruction.defines, value(pick()))
			case 2: // a load into a temporary
				instruction.uses = append(instruction.uses, value(pick()))
				instruction.defines = append(instruction.defines, temporary())
			case 3: // x = x + 1
				variable := pick()
				instruction.uses = append(instruction.uses, value(variable))
				instruction.defines = append(instruction.defines, value(variable))
			case 4: // a context store, its own result a temporary or the binding's value
				variable := pick()
				written := value(variable)
				instruction.contextStore = true
				instruction.defines = append(instruction.defines, written)
				if random.Intn(2) == 0 {
					result := temporary()
					instruction.defines = append(instruction.defines, result)
					instruction.result = result.id
				} else {
					instruction.result = written.id
				}
			case 5: // a temporary read by its value, wherever it was defined
				if len(temporaries) > 0 {
					instruction.uses = append(instruction.uses, adamicPlace{id: temporaries[random.Intn(len(temporaries))], tag: "t"})
				}
				instruction.defines = append(instruction.defines, temporary())
			case 6: // a write of the returns place
				if hasReturns {
					instruction.defines = append(instruction.defines, value("result"))
				} else {
					instruction.uses = append(instruction.uses, value(pick()))
				}
			case 7: // a read of a variable
				instruction.uses = append(instruction.uses, value(pick()))
			case 8: // a temporary defined again, which only the verifier should notice
				if len(temporaries) > 0 {
					instruction.defines = append(instruction.defines, adamicPlace{id: temporaries[random.Intn(len(temporaries))], tag: "t"})
				} else {
					instruction.defines = append(instruction.defines, temporary())
				}
			}
			block.instructions = append(block.instructions, instruction)
		}

		if random.Intn(7) == 0 {
			block.edges = append(block.edges, adamicEdge{to: target(), kind: ssa.Fallthrough})
		}
		for count := random.Intn(3); count > 0; count-- {
			block.edges = append(block.edges, adamicEdge{to: target(), kind: ssa.Real})
		}
		if random.Intn(10) == 0 {
			block.edges = append(block.edges, adamicEdge{to: target(), kind: ssa.Exceptional})
		}
		if !slices.ContainsFunc(block.edges, func(edge adamicEdge) bool { return edge.kind != ssa.Fallthrough }) && random.Intn(4) != 0 {
			block.returns = true
		}
		if random.Intn(3) == 0 {
			block.terminalUses = append(block.terminalUses, value(pick()))
		}
		if random.Intn(20) == 0 {
			block.terminalDefines = append(block.terminalDefines, temporary())
		}
	}
	return f
}
