package main

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// adaptKinds are the in-memory rewrites --adapt counts. Nothing here is written back to the
// test262 checkout. A rewrite that would change meaning is not applied: the test stays as written,
// and the refusal stays a fact about Adamic rather than about test262's spelling.
const (
	adaptVarDeclarationToLet = "var-to-let"
	adaptCallbackParameter   = "callback-param"
	adaptStrictEq            = "strict-eq"
	adaptThrowError          = "throw-error"
)

// adapted is one test body after --adapt, plus how many times each rewrite fired.
type adapted struct {
	Source string
	Counts map[string]int
}

// adaptSource rewrites a test body. If the body uses syntax the scan does not understand, the body
// comes back unchanged: a partial edit from a confused scan would be a meaning change we did not prove.
func adaptSource(source string) adapted {
	parsed := parseBody(source)
	if parsed.failed {
		return adapted{Source: source}
	}
	parsed.finish()
	if parsed.failed || len(parsed.edits) == 0 {
		return adapted{Source: source}
	}
	return adapted{Source: applyEdits(source, parsed.edits), Counts: parsed.counts}
}

type edit struct {
	start int
	end   int
	text  string
}

func applyEdits(source string, edits []edit) string {
	sort.Slice(edits, func(left int, right int) bool { return edits[left].start < edits[right].start })
	edited := source
	for index := len(edits) - 1; index >= 0; index-- {
		change := edits[index]
		edited = edited[:change.start] + change.text + edited[change.end:]
	}
	return edited
}

// jtype is a type the scan proved. A nil type is unknown, and unknown is never annotated and
// never used to justify rewriting ==.
type jtype struct {
	kind   string
	elem   *jtype
	fields []jfield
}

type jfield struct {
	name      string
	fieldType *jtype
}

func (kind *jtype) string() string {
	if kind == nil {
		return ""
	}
	switch kind.kind {
	case "number", "string", "boolean", "undefined", "null":
		return kind.kind
	case "array":
		inner := kind.elem.string()
		if inner == "" {
			return ""
		}
		if strings.Contains(inner, " ") {
			return "(" + inner + ")[]"
		}
		return inner + "[]"
	case "object":
		if len(kind.fields) == 0 {
			return ""
		}
		parts := make([]string, 0, len(kind.fields))
		for _, field := range kind.fields {
			rendered := field.fieldType.string()
			if rendered == "" || !identText(field.name) {
				return ""
			}
			parts = append(parts, field.name+": "+rendered)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case "union":
		return ""
	default:
		return ""
	}
}

func identText(name string) bool {
	if name == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(name)
	if !isIdentifierStart(first) {
		return false
	}
	for _, character := range name {
		if !isIdentifierPart(character) {
			return false
		}
	}
	return true
}

func sameType(left *jtype, right *jtype) bool {
	if left == nil || right == nil || left.kind != right.kind {
		return false
	}
	switch left.kind {
	case "number", "string", "boolean", "undefined", "null":
		return true
	case "array":
		return sameType(left.elem, right.elem)
	case "object":
		if len(left.fields) != len(right.fields) {
			return false
		}
		for index := range left.fields {
			if left.fields[index].name != right.fields[index].name ||
				!sameType(left.fields[index].fieldType, right.fields[index].fieldType) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// strictEqualOK reports whether == and === agree on every value of these two types.
// The same primitive does not coerce. Two objects compare by reference either way.
// null compared with undefined does coerce, and that pair is not the same kind, so it stays.
func strictEqualOk(left *jtype, right *jtype) bool {
	if left == nil || right == nil || left.kind != right.kind {
		return false
	}
	switch left.kind {
	case "number", "string", "boolean", "null", "undefined", "object", "array":
		return true
	default:
		return false
	}
}

var (
	typeNumber    = &jtype{kind: "number"}
	typeString    = &jtype{kind: "string"}
	typeBoolean   = &jtype{kind: "boolean"}
	typeUndefined = &jtype{kind: "undefined"}
	typeNull      = &jtype{kind: "null"}
)

func arrayOf(elem *jtype) *jtype {
	if elem == nil {
		return nil
	}
	return &jtype{kind: "array", elem: elem}
}

type texpr struct {
	kind      string
	name      string
	property  string
	scope     *scope
	function  *functionInfo
	left      *texpr
	right     *texpr
	elems     []*texpr
	fields    []namedExpression
	arrayCtor bool
}

type namedExpression struct {
	name       string
	expression *texpr
}

type binding struct {
	kind       string
	name       string
	function   *functionInfo
	init       *texpr
	assigns    []assignNote
	provenType *jtype
	poison     bool
	visiting   bool
}

type assignNote struct {
	rhs *texpr
	inc bool
}

type functionInfo struct {
	parameters []functionParameter
	scope      *scope
}

type functionParameter struct {
	name       string
	nameEnd    int
	typed      bool
	rest       bool
	pattern    bool
	hasDefault bool
}

type scope struct {
	kind          string
	parent        *scope
	functionScope *scope
	loop          *scope
	start         int
	end           int
	names         map[string]*binding
}

type reference struct {
	name   string
	scope  *scope
	at     int
	inInit *binding
}

type varDecl struct {
	name                 string
	binding              *binding
	nameAt               int
	block                *scope
	functionScope        *scope
	loop                 *scope
	declaredInLoopHeader bool
	statement            *varStatement
	unsafe               bool
}

type varStatement struct {
	keyword token
	decls   []*varDecl
}

type callNote struct {
	method    string
	receiver  *texpr
	arguments []*texpr
	viaCall   bool
}

type cmpNote struct {
	operator string
	start    int
	end      int
	left     *texpr
	right    *texpr
}

type throwNote struct {
	start int
	end   int
}

type lateAssign struct {
	name  string
	scope *scope
	note  assignNote
}

type parser struct {
	toks                  []token
	position              int
	scope                 *scope
	failed                bool
	unsafeVarDeclarations bool
	edits                 []edit
	counts                map[string]int
	refs                  []reference
	varStatements         []*varStatement
	calls                 []callNote
	cmps                  []cmpNote
	throws                []throwNote
	lateAssigns           []lateAssign
	initializing          *binding
	instanceOfTest262     bool
}

func parseBody(source string) *parser {
	parsed := &parser{toks: tokenize(source), counts: map[string]int{}}
	if parsed.toks == nil && strings.TrimSpace(source) != "" {
		parsed.failed = true
		return parsed
	}
	for index := 0; index+1 < len(parsed.toks); index++ {
		if parsed.toks[index].text == "instanceof" && parsed.toks[index+1].text == "Test262Error" {
			parsed.instanceOfTest262 = true
		}
	}
	parsed.scope = &scope{kind: "module", names: map[string]*binding{}, start: 0}
	parsed.scope.functionScope = parsed.scope
	parsed.parseStatements(true)
	if parsed.scope != nil && parsed.scope.kind == "module" {
		parsed.scope.end = len(parsed.toks)
	}
	if !parsed.failed && parsed.position < len(parsed.toks) {
		parsed.failed = true
	}
	return parsed
}

func (parser *parser) peek() token {
	if parser.position >= len(parser.toks) {
		return token{kind: "eof", text: "eof"}
	}
	return parser.toks[parser.position]
}

func (parser *parser) eof() bool { return parser.position >= len(parser.toks) }

func (parser *parser) next() token {
	tok := parser.peek()
	if parser.position < len(parser.toks) {
		parser.position++
	}
	return tok
}

func (parser *parser) is(text string) bool { return parser.peek().text == text }

func (parser *parser) fail() { parser.failed = true }

func (parser *parser) expect(text string) {
	if parser.failed {
		return
	}
	if !parser.is(text) {
		parser.fail()
		return
	}
	parser.next()
}

func (parser *parser) parseStatements(top bool) {
	for !parser.failed && !parser.eof() {
		if !top && parser.is("}") {
			return
		}
		before := parser.position
		parser.parseStatement()
		if parser.position == before {
			parser.fail()
			return
		}
	}
}

func (parser *parser) parseStatement() {
	if parser.failed || parser.eof() {
		return
	}
	switch parser.peek().text {
	case ";":
		parser.next()
		return
	case "{":
		parser.parseBlock()
		return
	case "var", "let", "const":
		parser.parseDeclaration(false)
		parser.semi()
		return
	case "function":
		parser.parseFunction(true)
		return
	case "class":
		parser.skipBraced()
		parser.unsafeVarDeclarations = true
		return
	case "if":
		parser.next()
		parser.expect("(")
		parser.parseSequence(false)
		parser.expect(")")
		parser.parseControlled()
		if parser.is("else") {
			parser.next()
			parser.parseControlled()
		}
		return
	case "for":
		parser.parseFor()
		return
	case "while":
		parser.next()
		loop := parser.push("loop")
		parser.expect("(")
		parser.parseSequence(false)
		parser.expect(")")
		parser.parseControlled()
		parser.pop(loop)
		return
	case "do":
		parser.next()
		loop := parser.push("loop")
		parser.parseControlled()
		parser.expect("while")
		parser.expect("(")
		parser.parseSequence(false)
		parser.expect(")")
		parser.semi()
		parser.pop(loop)
		return
	case "switch":
		parser.parseSwitch()
		return
	case "try":
		parser.parseTry()
		return
	case "throw":
		parser.parseThrow()
		return
	case "return":
		parser.next()
		if !parser.eof() && !parser.is("}") && !parser.is(";") && !parser.peek().newlineBefore {
			parser.parseSequence(false)
		}
		parser.semi()
		return
	case "break", "continue", "debugger":
		parser.next()
		if parser.peek().kind == "ident" &&
			!isKeyword(parser.peek().text) &&
			!parser.peek().newlineBefore &&
			!parser.is(";") &&
			!parser.is("}") {
			parser.next()
		}
		parser.semi()
		return
	case "import", "export", "with":
		parser.fail()
		return
	}
	if parser.peek().kind == "ident" &&
		!isKeyword(parser.peek().text) &&
		parser.position+1 < len(parser.toks) &&
		parser.toks[parser.position+1].text == ":" {
		parser.next()
		parser.next()
		parser.parseStatement()
		return
	}
	if parser.peek().text == "async" &&
		parser.position+1 < len(parser.toks) &&
		parser.toks[parser.position+1].text == "function" {
		parser.fail()
		return
	}
	parser.parseSequence(false)
	parser.semi()
}

func (parser *parser) parseControlled() {
	block := parser.push("block")
	parser.parseStatement()
	parser.pop(block)
}

func (parser *parser) parseBlock() {
	parser.expect("{")
	block := parser.push("block")
	parser.parseStatements(false)
	parser.pop(block)
	parser.expect("}")
}

func (parser *parser) push(kind string) *scope {
	child := &scope{
		kind:          kind,
		parent:        parser.scope,
		names:         map[string]*binding{},
		start:         parser.position,
		functionScope: parser.scope.functionScope,
		loop:          parser.scope.loop,
	}
	if kind == "func" {
		child.functionScope = child
		child.loop = nil
	}
	if kind == "loop" {
		child.loop = child
	}
	parser.scope = child
	return child
}

// pop ends child at the current token and makes its parent the open scope again.
func (parser *parser) pop(child *scope) {
	child.endAt(parser.position)
	if parser.scope == child {
		parser.scope = child.parent
	}
}

// endAt closes the scope at end, the token just past its last, which is known only once the scope is parsed.
func (child *scope) endAt(end int) {
	child.end = end
}

func (parser *parser) semi() {
	if parser.failed {
		return
	}
	if parser.is(";") {
		parser.next()
		return
	}
	if parser.eof() || parser.is("}") || parser.peek().newlineBefore {
		return
	}
	parser.fail()
}

func (parser *parser) parseDeclaration(forHeader bool) {
	keyword := parser.next()
	statement := &varStatement{keyword: keyword}
	for !parser.failed {
		if parser.peek().kind != "ident" || isKeyword(parser.peek().text) {
			parser.fail()
			return
		}
		nameTok := parser.next()
		binding := &binding{kind: keyword.text, name: nameTok.text}
		decl := &varDecl{
			name:                 nameTok.text,
			binding:              binding,
			nameAt:               parser.position - 1,
			block:                parser.scope,
			functionScope:        parser.scope.functionScope,
			loop:                 parser.scope.loop,
			declaredInLoopHeader: forHeader && keyword.text == "var",
			statement:            statement,
		}
		if keyword.text == "var" {
			existing := parser.scope.functionScope.names[nameTok.text]
			if existing == nil {
				parser.scope.functionScope.names[nameTok.text] = binding
			} else if existing.kind == "var" {
				existing.poison = true
				decl.binding = existing
				binding = existing
			} else {
				decl.unsafe = true
			}
		} else if _, exists := parser.scope.names[nameTok.text]; exists {
			binding.poison = true
			parser.scope.names[nameTok.text] = binding
		} else {
			parser.scope.names[nameTok.text] = binding
		}
		if parser.is("=") {
			parser.next()
			saved := parser.initializing
			parser.initializing = binding
			binding.init = parser.parseAssign(forHeader)
			parser.initializing = saved
			if binding.init != nil && binding.init.kind == "fn" && binding.function == nil {
				binding.function = binding.init.function
			}
		}
		statement.decls = append(statement.decls, decl)
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	if keyword.text == "var" {
		parser.varStatements = append(parser.varStatements, statement)
	}
}

func (parser *parser) parseFor() {
	parser.next()
	loop := parser.push("loop")
	parser.expect("(")
	switch {
	case parser.is("var"), parser.is("let"), parser.is("const"):
		parser.parseDeclaration(true)
		if parser.is("in") || parser.is("of") {
			parser.next()
			parser.parseAssign(false)
		} else {
			parser.expect(";")
			if !parser.is(";") {
				parser.parseSequence(false)
			}
			parser.expect(";")
			if !parser.is(")") {
				parser.parseSequence(false)
			}
		}
	case parser.is(";"):
		parser.next()
		if !parser.is(";") {
			parser.parseSequence(false)
		}
		parser.expect(";")
		if !parser.is(")") {
			parser.parseSequence(false)
		}
	default:
		parser.parseSequence(true)
		if parser.is("in") || parser.is("of") {
			parser.next()
			parser.parseAssign(false)
		} else {
			parser.expect(";")
			if !parser.is(";") {
				parser.parseSequence(false)
			}
			parser.expect(";")
			if !parser.is(")") {
				parser.parseSequence(false)
			}
		}
	}
	parser.expect(")")
	parser.parseControlled()
	parser.pop(loop)
}

func (parser *parser) parseSwitch() {
	parser.next()
	parser.expect("(")
	parser.parseSequence(false)
	parser.expect(")")
	parser.expect("{")
	block := parser.push("switch")
	for !parser.failed && !parser.eof() && !parser.is("}") {
		if parser.is("case") {
			parser.next()
			parser.parseSequence(false)
			parser.expect(":")
			continue
		}
		if parser.is("default") {
			parser.next()
			parser.expect(":")
			continue
		}
		before := parser.position
		parser.parseStatement()
		if parser.position == before {
			parser.fail()
			return
		}
	}
	parser.pop(block)
	parser.expect("}")
}

func (parser *parser) parseTry() {
	parser.next()
	parser.parseBlock()
	if parser.is("catch") {
		parser.next()
		parser.expect("(")
		catchScope := parser.push("block")
		if parser.peek().kind == "ident" && !isKeyword(parser.peek().text) {
			name := parser.next()
			catchScope.names[name.text] = &binding{kind: "catch", name: name.text, poison: true}
			if parser.is("if") {
				parser.fail()
				return
			}
		} else {
			parser.skipBalanced(parser.peek().text, matchingClose(parser.peek().text))
		}
		parser.expect(")")
		parser.parseBlock()
		parser.pop(catchScope)
	}
	if parser.is("finally") {
		parser.next()
		parser.parseBlock()
	}
}

func (parser *parser) parseThrow() {
	parser.next()
	if parser.peek().newlineBefore {
		parser.fail()
		return
	}
	if parser.is("new") &&
		parser.position+1 < len(parser.toks) &&
		parser.toks[parser.position+1].text == "Test262Error" &&
		!parser.instanceOfTest262 {
		name := parser.toks[parser.position+1]
		parser.throws = append(parser.throws, throwNote{start: name.start, end: name.end})
	}
	parser.parseSequence(false)
	parser.semi()
}

func (parser *parser) parseFunction(statement bool) *functionInfo {
	parser.next()
	var name string
	var nameTok token
	if parser.peek().kind == "ident" && !isKeyword(parser.peek().text) {
		nameTok = parser.next()
		name = nameTok.text
	} else if statement {
		parser.fail()
		return nil
	}
	functionScope := parser.push("func")
	info := &functionInfo{scope: functionScope}
	if statement && name != "" {
		binding := &binding{kind: "func", name: name, function: info}
		parent := functionScope.parent
		if existing := parent.names[name]; existing != nil {
			existing.poison = true
			existing.function = nil
		} else {
			parent.names[name] = binding
		}
	}
	info.parameters = parser.parseParamList(functionScope)
	if parser.is(":") {
		parser.next()
		parser.skipType()
	}
	parser.expect("{")
	if !statement && name != "" {
		// The expression's own name is visible inside it, and it is not the binding a call site sees.
		functionScope.names[name] = &binding{kind: "func", name: name, poison: true}
	}
	parser.parseStatements(false)
	parser.expect("}")
	parser.pop(functionScope)
	return info
}

// parseParamList reads a parameter list, declares each named parameter in functionScope, and returns the
// parameters in order.
func (parser *parser) parseParamList(functionScope *scope) []functionParameter {
	var parameters []functionParameter
	parser.expect("(")
	for !parser.failed && !parser.is(")") && !parser.eof() {
		parameter := functionParameter{}
		if parser.is("...") {
			parser.next()
			parameter.rest = true
		}
		if parser.is("{") || parser.is("[") {
			parameter.pattern = true
			parser.skipBalanced(parser.peek().text, matchingClose(parser.peek().text))
		} else if parser.peek().kind == "ident" && !isKeyword(parser.peek().text) {
			name := parser.next()
			parameter.name = name.text
			parameter.nameEnd = name.end
			if parser.is(":") {
				parameter.typed = true
				parser.next()
				parser.skipType()
			}
			if parser.is("=") {
				parameter.hasDefault = true
				parser.next()
				parser.parseAssign(false)
			}
			if parameter.name != "" {
				functionScope.names[parameter.name] = &binding{kind: "param", name: parameter.name}
			}
		} else {
			parser.fail()
			break
		}
		parameters = append(parameters, parameter)
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	parser.expect(")")
	return parameters
}

func (parser *parser) skipType() {
	depth := 0
	for !parser.failed && !parser.eof() {
		text := parser.peek().text
		if depth == 0 && (text == "," || text == ")" || text == "=" || text == "{" || text == ";" || text == "=>") {
			return
		}
		if text == "(" || text == "{" || text == "[" || text == "<" {
			depth++
		} else if text == ")" || text == "}" || text == "]" || text == ">" {
			depth--
			if depth < 0 {
				return
			}
		}
		parser.next()
	}
}

func matchingClose(open string) string {
	switch open {
	case "{":
		return "}"
	case "[":
		return "]"
	case "(":
		return ")"
	default:
		return ""
	}
}

func (parser *parser) skipBalanced(open string, close string) {
	if close == "" || !parser.is(open) {
		parser.fail()
		return
	}
	depth := 0
	for !parser.eof() {
		text := parser.next().text
		if text == open {
			depth++
		} else if text == close {
			depth--
			if depth == 0 {
				return
			}
		}
	}
	parser.fail()
}

func (parser *parser) skipBraced() {
	for !parser.failed && !parser.eof() && !parser.is("{") {
		switch parser.peek().text {
		case "(", "[":
			open := parser.peek().text
			parser.skipBalanced(open, matchingClose(open))
		default:
			parser.next()
		}
	}
	parser.skipBalanced("{", "}")
}

func (parser *parser) parseSequence(noIn bool) *texpr {
	expression := parser.parseAssign(noIn)
	for parser.is(",") && !parser.failed {
		parser.next()
		expression = parser.parseAssign(noIn)
	}
	return expression
}

func (parser *parser) parseAssign(noIn bool) *texpr {
	left := parser.parseConditional(noIn)
	if parser.failed || left == nil {
		return left
	}
	operator := parser.peek().text
	if operator == "=" ||
		operator == "+=" ||
		operator == "-=" ||
		operator == "*=" ||
		operator == "/=" ||
		operator == "%=" {
		parser.next()
		right := parser.parseAssign(noIn)
		if left.kind == "name" {
			note := assignNote{rhs: right}
			if operator != "=" {
				note.rhs = &texpr{kind: "unknown"}
				note.inc = false
			}
			if binding := lookup(left.scope, left.name); binding != nil {
				binding.assigns = append(binding.assigns, note)
			} else {
				parser.lateAssigns = append(
					parser.lateAssigns,
					lateAssign{name: left.name, scope: left.scope, note: note},
				)
			}
		}
		if operator == "=" {
			return right
		}
		return &texpr{kind: "unknown"}
	}
	return left
}

func (parser *parser) parseConditional(noIn bool) *texpr {
	expression := parser.parseBinary(noIn, 1)
	if !parser.is("?") {
		return expression
	}
	parser.next()
	yes := parser.parseAssign(false)
	parser.expect(":")
	no := parser.parseAssign(noIn)
	return &texpr{kind: "ternary", left: yes, right: no, elems: []*texpr{expression}}
}

func (parser *parser) parseBinary(noIn bool, minimum int) *texpr {
	left := parser.parseUnary()
	for !parser.failed {
		operator := parser.peek()
		prec := precedence(operator.text, noIn)
		if prec < minimum {
			break
		}
		parser.next()
		right := parser.parseBinary(noIn, prec+1)
		if (operator.text == "==" || operator.text == "!=") && left != nil && right != nil {
			parser.cmps = append(
				parser.cmps,
				cmpNote{operator: operator.text, start: operator.start, end: operator.end, left: left, right: right},
			)
		}
		kind := "unknown"
		switch operator.text {
		case "==", "!=", "===", "!==", "<", ">", "<=", ">=", "instanceof", "in":
			kind = "bool"
		case "+":
			kind = "add"
		case "-":
			kind = "sub"
		case "*", "/", "%":
			kind = "mul"
		case "&&", "||", "??":
			kind = "logic"
		}
		left = &texpr{kind: kind, left: left, right: right}
	}
	return left
}

func precedence(operator string, noIn bool) int {
	switch operator {
	case "??":
		return 1
	case "||":
		return 2
	case "&&":
		return 3
	case "==", "!=", "===", "!==":
		return 4
	case "<", ">", "<=", ">=", "instanceof":
		return 5
	case "in":
		if noIn {
			return 0
		}
		return 5
	case "<<", ">>", ">>>":
		return 6
	case "+", "-":
		return 7
	case "*", "/", "%":
		return 8
	default:
		return 0
	}
}

func (parser *parser) parseUnary() *texpr {
	switch parser.peek().text {
	case "++", "--":
		parser.next()
		operand := parser.parseUnary()
		parser.noteInc(operand)
		return &texpr{kind: "inc", left: operand}
	case "+", "-", "!", "~", "typeof", "void", "delete":
		operator := parser.next().text
		operand := parser.parseUnary()
		switch operator {
		case "typeof":
			return &texpr{kind: "typeof", left: operand}
		case "void":
			return &texpr{kind: "void"}
		case "!":
			return &texpr{kind: "bool"}
		case "+":
			return &texpr{kind: "num"}
		case "-":
			if operand != nil && operand.kind == "num" {
				return operand
			}
			return &texpr{kind: "num", left: operand}
		default:
			return &texpr{kind: "unknown"}
		}
	case "await", "yield":
		parser.fail()
		return nil
	}
	return parser.parsePostfix()
}

func (parser *parser) noteInc(operand *texpr) {
	if operand == nil || operand.kind != "name" {
		return
	}
	note := assignNote{inc: true}
	if binding := lookup(operand.scope, operand.name); binding != nil {
		binding.assigns = append(binding.assigns, note)
	} else {
		parser.lateAssigns = append(
			parser.lateAssigns,
			lateAssign{name: operand.name, scope: operand.scope, note: note},
		)
	}
}

func (parser *parser) parsePostfix() *texpr {
	expression := parser.parsePrimary()
	for !parser.failed && expression != nil {
		switch {
		case parser.is(".") || parser.is("?."):
			optional := parser.next().text == "?."
			if optional && parser.is("(") {
				parser.parseCall(&texpr{kind: "unknown"})
				expression = &texpr{kind: "unknown"}
				continue
			}
			name := parser.peek()
			if name.kind != "ident" {
				parser.fail()
				return expression
			}
			parser.next()
			expression = &texpr{kind: "member", property: name.text, left: expression}
		case parser.is("("):
			if expression.kind == "name" && expression.name == "Array" {
				call := parser.finishCall(expression)
				expression = &texpr{kind: "array", elems: call, arrayCtor: true}
				continue
			}
			expression = parser.parseCall(expression)
		case parser.is("["):
			parser.next()
			parser.parseSequence(false)
			parser.expect("]")
			expression = &texpr{kind: "index", left: expression}
		case (parser.is("++") || parser.is("--")) && !parser.peek().newlineBefore:
			parser.noteInc(expression)
			parser.next()
			expression = &texpr{kind: "inc", left: expression}
		default:
			return expression
		}
	}
	return expression
}

func (parser *parser) parseCall(callee *texpr) *texpr {
	arguments := parser.finishCall(callee)
	parser.noteCall(callee, arguments)
	return &texpr{kind: "call", left: callee, elems: arguments}
}

func (parser *parser) finishCall(callee *texpr) []*texpr {
	parser.expect("(")
	var arguments []*texpr
	for !parser.failed && !parser.is(")") && !parser.eof() {
		if parser.is("...") {
			parser.next()
			parser.parseAssign(false)
			arguments = append(arguments, &texpr{kind: "unknown"})
		} else {
			arguments = append(arguments, parser.parseAssign(false))
		}
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	parser.expect(")")
	_ = callee
	return arguments
}

func (parser *parser) noteCall(callee *texpr, arguments []*texpr) {
	if callee == nil || callee.kind != "member" {
		return
	}
	if callee.property == "call" &&
		callee.left != nil &&
		callee.left.kind == "member" &&
		callbackMethod(callee.left.property) {
		parser.calls = append(
			parser.calls,
			callNote{method: callee.left.property, receiver: callee.left.left, arguments: arguments, viaCall: true},
		)
		return
	}
	if callbackMethod(callee.property) {
		parser.calls = append(
			parser.calls,
			callNote{method: callee.property, receiver: callee.left, arguments: arguments},
		)
	}
}

func callbackMethod(name string) bool {
	switch name {
	case "forEach", "map", "filter", "every", "some", "find", "findIndex", "findLast", "findLastIndex",
		"flatMap", "sort", "reduce", "reduceRight", "replace", "replaceAll":
		return true
	default:
		return false
	}
}

func (parser *parser) parsePrimary() *texpr {
	tok := parser.peek()
	switch tok.kind {
	case "num":
		parser.next()
		if strings.HasSuffix(tok.text, "n") {
			return &texpr{kind: "unknown"}
		}
		return &texpr{kind: "num"}
	case "str":
		parser.next()
		return &texpr{kind: "str"}
	case "regexp":
		parser.next()
		return &texpr{kind: "unknown"}
	case "tmpl":
		parser.next()
		if strings.Contains(tok.text, "${") {
			// A template can close over a var. Missing that reference would make var to let a lie,
			// so the whole file keeps its vars. The template text itself is not rewritten.
			parser.unsafeVarDeclarations = true
		}
		return &texpr{kind: "str"}
	}
	switch tok.text {
	case "[":
		return parser.parseArray()
	case "{":
		return parser.parseObject()
	case "function":
		return &texpr{kind: "fn", function: parser.parseFunction(false)}
	case "new":
		return parser.parseNew()
	case "(":
		if parser.looksArrow() {
			return parser.parseArrow()
		}
		parser.next()
		expression := parser.parseSequence(false)
		parser.expect(")")
		return expression
	case "ident":
		return parser.parseIdent()
	}
	if tok.kind == "ident" {
		return parser.parseIdent()
	}
	parser.fail()
	return nil
}

func (parser *parser) parseNew() *texpr {
	parser.next()
	expression := parser.parsePostfix()
	if expression != nil && expression.arrayCtor {
		return expression
	}
	if expression != nil &&
		expression.kind == "call" &&
		expression.left != nil &&
		expression.left.kind == "name" &&
		expression.left.name == "Array" {
		return &texpr{kind: "array", elems: expression.elems, arrayCtor: true}
	}
	return &texpr{kind: "unknown"}
}

func (parser *parser) parseIdent() *texpr {
	tok := parser.next()
	switch tok.text {
	case "true", "false":
		return &texpr{kind: "bool"}
	case "null":
		return &texpr{kind: "null"}
	case "undefined":
		if lookup(parser.scope, "undefined") == nil {
			return &texpr{kind: "undefined"}
		}
	case "NaN", "Infinity":
		if lookup(parser.scope, tok.text) == nil {
			return &texpr{kind: "num"}
		}
	}
	if isKeyword(tok.text) {
		parser.fail()
		return nil
	}
	if parser.is("=>") {
		functionScope := parser.push("func")
		functionScope.names[tok.text] = &binding{kind: "param", name: tok.text}
		return parser.finishArrow([]functionParameter{{name: tok.text, nameEnd: tok.end}}, functionScope)
	}
	resolved := lookup(parser.scope, tok.text)
	inInit := parser.initializing
	if resolved == nil || resolved != parser.initializing {
		inInit = nil
	}
	parser.refs = append(
		parser.refs,
		reference{name: tok.text, scope: parser.scope, at: parser.position - 1, inInit: inInit},
	)
	return &texpr{kind: "name", name: tok.text, scope: parser.scope}
}

func (parser *parser) parseArray() *texpr {
	parser.expect("[")
	var elems []*texpr
	hole := false
	for !parser.failed && !parser.is("]") && !parser.eof() {
		if parser.is(",") {
			hole = true
			parser.next()
			continue
		}
		if parser.is("...") {
			parser.next()
			parser.parseAssign(false)
			hole = true
		} else {
			elems = append(elems, parser.parseAssign(false))
		}
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	parser.expect("]")
	if hole {
		return &texpr{kind: "unknown"}
	}
	return &texpr{kind: "array", elems: elems}
}

func (parser *parser) parseObject() *texpr {
	parser.expect("{")
	var fields []namedExpression
	pure := true
	for !parser.failed && !parser.is("}") && !parser.eof() {
		if parser.is("...") {
			parser.next()
			parser.parseAssign(false)
			pure = false
		} else if parser.is("[") {
			parser.skipBalanced("[", "]")
			parser.parseMethodTail(true)
			pure = false
		} else if parser.peek().kind == "ident" || parser.peek().kind == "str" || parser.peek().kind == "num" {
			key := parser.next()
			name := key.text
			if key.kind == "str" && len(name) >= 2 {
				name = name[1 : len(name)-1]
			}
			if isModifier(key.text) &&
				(parser.peek().kind == "ident" || parser.peek().kind == "str" || parser.is("[")) {
				pure = false
				if parser.is("[") {
					parser.skipBalanced("[", "]")
				} else {
					parser.next()
				}
				parser.parseMethodTail(true)
			} else if parser.is("(") {
				parser.parseMethodTail(false)
				pure = false
			} else if parser.is(":") {
				parser.next()
				fields = append(fields, namedExpression{name: name, expression: parser.parseAssign(false)})
			} else if (parser.is(",") || parser.is("}")) && key.kind == "ident" && !isKeyword(key.text) {
				fields = append(
					fields,
					namedExpression{name: name, expression: &texpr{kind: "name", name: name, scope: parser.scope}},
				)
				resolved := lookup(parser.scope, name)
				inInit := parser.initializing
				if resolved != parser.initializing {
					inInit = nil
				}
				parser.refs = append(
					parser.refs,
					reference{name: name, scope: parser.scope, at: parser.position - 1, inInit: inInit},
				)
			} else {
				parser.fail()
				return nil
			}
		} else {
			parser.fail()
			return nil
		}
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	parser.expect("}")
	if !pure {
		return &texpr{kind: "unknown"}
	}
	return &texpr{kind: "object", fields: fields}
}

func isModifier(text string) bool {
	return text == "get" || text == "set" || text == "async" || text == "static"
}

func (parser *parser) parseMethodTail(alreadyNamed bool) {
	if !alreadyNamed && !parser.is("(") {
		parser.fail()
		return
	}
	if !parser.is("(") {
		parser.fail()
		return
	}
	functionScope := parser.push("func")
	parser.parseParamList(functionScope)
	parser.expect("{")
	parser.parseStatements(false)
	parser.expect("}")
	parser.pop(functionScope)
}

func (parser *parser) looksArrow() bool {
	if !parser.is("(") {
		return false
	}
	depth := 0
	for index := parser.position; index < len(parser.toks); index++ {
		text := parser.toks[index].text
		if text == "(" {
			depth++
		} else if text == ")" {
			depth--
			if depth == 0 {
				return index+1 < len(parser.toks) && parser.toks[index+1].text == "=>"
			}
		}
	}
	return false
}

func (parser *parser) parseArrow() *texpr {
	parser.next()
	functionScope := parser.push("func")
	var parameters []functionParameter
	for !parser.failed && !parser.is(")") && !parser.eof() {
		parameter := functionParameter{}
		if parser.is("...") {
			parser.next()
			parameter.rest = true
		}
		if parser.is("[") || parser.is("{") {
			parameter.pattern = true
			open := parser.peek().text
			parser.skipBalanced(open, matchingClose(open))
		} else if parser.peek().kind == "ident" && !isKeyword(parser.peek().text) {
			name := parser.next()
			parameter.name = name.text
			parameter.nameEnd = name.end
			if parser.is(":") {
				parameter.typed = true
				parser.next()
				parser.skipType()
			}
			if parser.is("=") {
				parameter.hasDefault = true
				parser.next()
				parser.parseAssign(false)
			}
			functionScope.names[parameter.name] = &binding{kind: "param", name: parameter.name}
		} else {
			parser.fail()
			break
		}
		parameters = append(parameters, parameter)
		if parser.is(",") {
			parser.next()
			continue
		}
		break
	}
	parser.expect(")")
	return parser.finishArrow(parameters, functionScope)
}

func (parser *parser) finishArrow(parameters []functionParameter, functionScope *scope) *texpr {
	info := &functionInfo{parameters: parameters, scope: functionScope}
	parser.expect("=>")
	if parser.is("{") {
		parser.next()
		parser.parseStatements(false)
		parser.expect("}")
	} else {
		parser.parseAssign(false)
	}
	parser.pop(functionScope)
	return &texpr{kind: "fn", function: info}
}

func isKeyword(text string) bool {
	switch text {
	case "break", "case", "catch", "class", "const", "continue", "debugger", "default", "delete",
		"do", "else", "export", "extends", "finally", "for", "function", "if", "import", "in",
		"instanceof", "let", "new", "return", "super", "switch", "this", "throw", "try", "typeof",
		"var", "void", "while", "with", "yield", "await", "enum", "true", "false", "null", "static",
		"of":
		return true
	default:
		return false
	}
}

func lookup(scope *scope, name string) *binding {
	for current := scope; current != nil; current = current.parent {
		if binding := current.names[name]; binding != nil {
			return binding
		}
	}
	return nil
}

func (parser *parser) finish() {
	if parser.failed {
		return
	}
	for _, late := range parser.lateAssigns {
		if binding := lookup(late.scope, late.name); binding != nil {
			binding.assigns = append(binding.assigns, late.note)
		}
	}
	if !parser.unsafeVarDeclarations {
		parser.rewriteVarDeclarations()
	}
	parser.annotateCallbacks()
	parser.rewriteEquals()
	parser.rewriteThrows()
}

func (parser *parser) rewriteVarDeclarations() {
	for _, statement := range parser.varStatements {
		safe := len(statement.decls) > 0
		for _, decl := range statement.decls {
			if !parser.declSafe(decl) {
				safe = false
				break
			}
		}
		if !safe {
			continue
		}
		parser.edits = append(
			parser.edits,
			edit{start: statement.keyword.start, end: statement.keyword.end, text: "let"},
		)
		parser.counts[adaptVarDeclarationToLet] += len(statement.decls)
	}
}

func (parser *parser) declSafe(decl *varDecl) bool {
	if decl.unsafe || decl.binding == nil || decl.binding.poison {
		return false
	}
	if decl.block != nil && decl.block.kind == "switch" {
		// `let` directly in a switch case is a syntax error. A brace inside the case is its own block.
		return false
	}
	decls := 0
	for _, statement := range parser.varStatements {
		for _, other := range statement.decls {
			if other.binding == decl.binding {
				decls++
			}
		}
	}
	if decls != 1 {
		return false
	}
	for _, reference := range parser.refs {
		binding := lookup(reference.scope, reference.name)
		if binding != decl.binding {
			continue
		}
		if reference.inInit == decl.binding {
			return false
		}
		// A use whose token sits before the declarator is the var/let split: var reads undefined,
		// let is in the temporal dead zone. That includes a closure written above the declarator.
		if reference.at >= 0 && reference.at < decl.nameAt {
			return false
		}
		// let is scoped to the block that holds the declarator. A read from outside that block,
		// including from a function that is not inside it, would stop seeing the binding.
		if decl.block != nil && !scopeWithin(reference.scope, decl.block) {
			return false
		}
		if parser.capturedAcrossLoop(decl, reference) {
			return false
		}
	}
	return true
}

func (parser *parser) capturedAcrossLoop(decl *varDecl, reference reference) bool {
	if reference.scope == nil || reference.scope.functionScope == decl.functionScope {
		return false
	}
	for scope := reference.scope; scope != nil && scope != decl.functionScope; scope = scope.parent {
		if scope.kind != "loop" {
			continue
		}
		if decl.declaredInLoopHeader && decl.loop == scope {
			return true
		}
		if decl.block != scope && scopeWithin(decl.block, scope) {
			return true
		}
	}
	return false
}

func scopeWithin(inner *scope, outer *scope) bool {
	for current := inner; current != nil; current = current.parent {
		if current == outer {
			return true
		}
	}
	return false
}

func (parser *parser) annotateCallbacks() {
	groups := map[*functionInfo][][]*jtype{}
	for _, call := range parser.calls {
		callback := parser.callbackFunction(call)
		if callback == nil {
			continue
		}
		groups[callback] = append(groups[callback], parser.inferCall(call))
	}
	for callback, inferences := range groups {
		if len(inferences) == 0 {
			continue
		}
		for index, parameter := range callback.parameters {
			if parameter.name == "" || parameter.typed || parameter.rest || parameter.pattern || parameter.hasDefault {
				continue
			}
			var chosen *jtype
			agree := true
			for _, inference := range inferences {
				if inference == nil || index >= len(inference) || inference[index] == nil {
					agree = false
					break
				}
				if chosen == nil {
					chosen = inference[index]
					continue
				}
				if !sameType(chosen, inference[index]) {
					agree = false
					break
				}
			}
			if !agree || chosen == nil {
				continue
			}
			rendered := chosen.string()
			if rendered == "" {
				continue
			}
			parser.edits = append(
				parser.edits,
				edit{start: parameter.nameEnd, end: parameter.nameEnd, text: ": " + rendered},
			)
			parser.counts[adaptCallbackParameter]++
			if callback.scope != nil {
				if binding := callback.scope.names[parameter.name]; binding != nil && binding.kind == "param" {
					binding.provenType = chosen
				}
			}
		}
	}
}

func (parser *parser) callbackFunction(call callNote) *functionInfo {
	index := 0
	if call.method == "replace" || call.method == "replaceAll" {
		index = 1
	}
	if call.viaCall {
		index++
	}
	if index >= len(call.arguments) || call.arguments[index] == nil || call.arguments[index].kind != "name" {
		return nil
	}
	argument := call.arguments[index]
	binding := lookup(argument.scope, argument.name)
	if binding == nil || binding.function == nil || binding.poison {
		return nil
	}
	return binding.function
}

func (parser *parser) inferCall(call callNote) []*jtype {
	if call.method == "replace" || call.method == "replaceAll" {
		return []*jtype{typeString}
	}
	elem := parser.receiverElem(call)
	if elem == nil {
		return nil
	}
	numberAndArray := []*jtype{typeNumber, arrayOf(elem)}
	switch call.method {
	case "sort":
		return []*jtype{elem, elem}
	case "reduce", "reduceRight":
		initIndex := 1
		if call.viaCall {
			initIndex = 2
		}
		if len(call.arguments) > initIndex {
			initType := parser.eval(call.arguments[initIndex])
			if initType == nil {
				return nil
			}
			return append([]*jtype{initType, elem}, numberAndArray...)
		}
		return append([]*jtype{elem, elem}, numberAndArray...)
	default:
		return append([]*jtype{elem}, numberAndArray...)
	}
}

func (parser *parser) receiverElem(call callNote) *jtype {
	var receiver *texpr
	if call.viaCall {
		if len(call.arguments) == 0 {
			return nil
		}
		receiver = call.arguments[0]
	} else {
		receiver = call.receiver
	}
	jtype := parser.eval(receiver)
	if jtype == nil || jtype.kind != "array" || jtype.elem == nil {
		return nil
	}
	return jtype.elem
}

func (parser *parser) rewriteEquals() {
	for _, cmp := range parser.cmps {
		if !strictEqualOk(parser.eval(cmp.left), parser.eval(cmp.right)) {
			continue
		}
		text := "==="
		if cmp.operator == "!=" {
			text = "!=="
		}
		parser.edits = append(parser.edits, edit{start: cmp.start, end: cmp.end, text: text})
		parser.counts[adaptStrictEq]++
	}
}

func (parser *parser) rewriteThrows() {
	for _, throw := range parser.throws {
		parser.edits = append(parser.edits, edit{start: throw.start, end: throw.end, text: "Error"})
		parser.counts[adaptThrowError]++
	}
}

func (parser *parser) eval(expression *texpr) *jtype {
	if expression == nil {
		return nil
	}
	switch expression.kind {
	case "num":
		return typeNumber
	case "str":
		return typeString
	case "bool":
		return typeBoolean
	case "null":
		return typeNull
	case "undefined", "void":
		return typeUndefined
	case "typeof":
		return typeString
	case "name":
		binding := lookup(expression.scope, expression.name)
		if binding == nil {
			if expression.name == "undefined" {
				return typeUndefined
			}
			return nil
		}
		return binding.resolveType(parser)
	case "array":
		return parser.evalArray(expression)
	case "object":
		return parser.evalObject(expression)
	case "member":
		if expression.property == "length" {
			receiverType := parser.eval(expression.left)
			if receiverType != nil && (receiverType.kind == "array" || receiverType.kind == "string") {
				return typeNumber
			}
		}
		return nil
	case "add":
		return addType(parser.eval(expression.left), parser.eval(expression.right))
	case "sub", "mul":
		left := parser.eval(expression.left)
		right := parser.eval(expression.right)
		if left != nil && right != nil && left.kind == "number" && right.kind == "number" {
			return typeNumber
		}
		return nil
	case "inc":
		inner := parser.eval(expression.left)
		if inner != nil && inner.kind == "number" {
			return typeNumber
		}
		return nil
	case "ternary":
		left := parser.eval(expression.left)
		right := parser.eval(expression.right)
		if sameType(left, right) {
			return left
		}
		return nil
	case "logic":
		return nil
	default:
		return nil
	}
}

// resolveType is the type binding holds everywhere, its initializer's and every write's, read through parser, or nil
// when any is unknown or they disagree. A parameter, function or catch binding has only the type an annotation gave
// it. The binding keeps what it learns: the proven type, the visiting mark that stops a cycle, and the poison of
// writes that disagree, so each binding is evaluated once.
func (binding *binding) resolveType(parser *parser) *jtype {
	if binding == nil || binding.poison {
		return nil
	}
	if binding.kind == "param" || binding.kind == "func" || binding.kind == "catch" {
		return binding.provenType
	}
	if binding.provenType != nil || binding.visiting {
		return binding.provenType
	}
	binding.visiting = true
	var jtype *jtype
	if binding.init != nil {
		jtype = parser.eval(binding.init)
	}
	for _, assign := range binding.assigns {
		if assign.inc {
			if jtype == nil || jtype.kind != "number" {
				jtype = nil
				binding.poison = true
				break
			}
			continue
		}
		rhs := parser.eval(assign.rhs)
		if jtype == nil {
			jtype = rhs
			continue
		}
		if rhs == nil || !sameType(jtype, rhs) {
			jtype = nil
			binding.poison = true
			break
		}
	}
	binding.visiting = false
	if binding.poison {
		return nil
	}
	binding.provenType = jtype
	return jtype
}

func (parser *parser) evalArray(expression *texpr) *jtype {
	if expression.arrayCtor && len(expression.elems) == 1 {
		only := parser.eval(expression.elems[0])
		if only != nil && only.kind == "number" {
			return nil
		}
	}
	if len(expression.elems) == 0 {
		return nil
	}
	var elem *jtype
	for _, item := range expression.elems {
		next := parser.eval(item)
		if next == nil {
			return nil
		}
		if elem == nil {
			elem = next
			continue
		}
		if sameType(elem, next) {
			continue
		}
		if elem.kind == "object" || next.kind == "object" || elem.kind == "array" || next.kind == "array" {
			return nil
		}
		merged := mergeUnion(elem, next)
		if merged == nil {
			return nil
		}
		elem = merged
	}
	if elem != nil && elem.kind == "union" {
		return nil
	}
	return arrayOf(elem)
}

func mergeUnion(left *jtype, right *jtype) *jtype {
	// Mixed primitive arrays are a real lowering gap (an array of a union). Leaving the element
	// unknown means the callback stays unannotated instead of being labeled with a type stage 0
	// cannot lower, which would just move the refusal.
	_ = left
	_ = right
	return nil
}

func (parser *parser) evalObject(expression *texpr) *jtype {
	if len(expression.fields) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var fields []jfield
	for _, field := range expression.fields {
		if !identText(field.name) || seen[field.name] {
			return nil
		}
		seen[field.name] = true
		jtype := parser.eval(field.expression)
		if jtype == nil || jtype.string() == "" {
			return nil
		}
		fields = append(fields, jfield{name: field.name, fieldType: jtype})
	}
	return &jtype{kind: "object", fields: fields}
}

func addType(left *jtype, right *jtype) *jtype {
	if left == nil || right == nil {
		return nil
	}
	if left.kind == "number" && right.kind == "number" {
		return typeNumber
	}
	if (left.kind == "string" || right.kind == "string") && additivePrimitive(left) && additivePrimitive(right) {
		return typeString
	}
	return nil
}

func additivePrimitive(kind *jtype) bool {
	switch kind.kind {
	case "number", "string", "boolean":
		return true
	default:
		return false
	}
}
