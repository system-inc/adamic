package generate

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/internal/apple/naming"
)

type definition struct {
	node        *node
	declaration naming.Declaration
	output      naming.Output
	members     []string
	values      []string
	options     bool
	// emitted marks a class or protocol written out; a class is written after its superclass, so
	// it can see what its ancestors' members are called.
	emitted bool
	// surface is every member the class has by Adamic name, its own and its ancestors', static
	// (true) and instance apart, so a subclass can reconcile its members with what it inherits.
	surface map[bool]map[string][]member
}

// member is one declaration under a name: a property, or one overload of a method.
type member struct {
	selector   string
	property   bool
	adamic     string        // a property's type
	text       string        // a method's declaration, re-declared by a subclass that overloads its name
	references []*definition // the types that text names, for the subclass's imports
}
type module struct {
	imports      map[string]string
	declarations []string
	comments     []string
}
type generator struct {
	configuration Configuration
	nodes         []*node
	types         map[string]*definition
	sources       map[string][]byte
	modules       map[string]*module
	declarations  []naming.Declaration
	checks        []checkCall
	implements    []implementCheck
	// bound is every method a binding sends, -[Class selector], what leaves.go counts a program can
	// hand an instance.
	bound map[string]bool
	// holdsTable is what leaves derives every non-leaf class holds (leaves.go).
	holdsTable  []byte
	importError error
}
type nativeType struct {
	tag, adamic, cType, header string
	reference                  *definition
	nullable                   bool
	// A block's parameters, what Apple hands the closure; their types are imports too.
	members []nativeType
	// hidden is a target whose action argument carries it: the two are one closure.
	hidden bool
}

// references are the bound types a native type names, its own and a block's members'.
func (nativeType nativeType) references() []*definition {
	references := []*definition{}
	if nativeType.reference != nil {
		references = append(references, nativeType.reference)
	}
	for _, member := range nativeType.members {
		references = append(references, member.references()...)
	}
	return references
}

func cleanType(text string) string {
	cleaned := text
	for _, qualifier := range []string{
		"_Nonnull",
		"_Nullable",
		"_Null_unspecified",
		"const ",
		"volatile ",
		"__kindof ",
	} {
		cleaned = strings.ReplaceAll(cleaned, qualifier, "")
	}
	return strings.TrimSpace(cleaned)
}
func (generator *generator) getModule(path string) *module {
	existing := generator.modules[path]
	if existing == nil {
		existing = &module{imports: map[string]string{}}
		generator.modules[path] = existing
	}
	return existing
}
func (generator *generator) addImport(module *module, own string, definition *definition) {
	if definition != nil && definition.output.Module != own {
		if other, exists := module.imports[definition.output.Name]; exists && other != definition.output.Module {
			generator.importError = fmt.Errorf(
				"module %s imports %s from both %s and %s",
				own,
				definition.output.Name,
				other,
				definition.output.Module,
			)
			return
		}
		for _, local := range generator.types {
			if local.output.Module == own && local.output.Name == definition.output.Name {
				generator.importError = fmt.Errorf(
					"module %s imports %s from %s but already exports that name",
					own,
					definition.output.Name,
					definition.output.Module,
				)
				return
			}
		}
		module.imports[definition.output.Name] = definition.output.Module
	}
}
func children(parent *node, kind string) []*node {
	var result []*node
	for _, child := range parent.Children {
		if child.Kind == kind {
			result = append(result, child)
		}
	}
	return result
}
func has(node *node, kind string) bool { return len(children(node, kind)) > 0 }
func (generator *generator) text(location location) (string, error) {
	if !location.Valid {
		return "", fmt.Errorf("attribute has no source range")
	}
	name, absolutePathError := filepath.Abs(location.File)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	source, ok := generator.sources[name]
	if !ok {
		var readSourceError error
		source, readSourceError = generator.configuration.ReadSource(name)
		if readSourceError != nil {
			return "", readSourceError
		}
		generator.sources[name] = source
	}
	if location.Offset < 0 || location.Offset >= len(source) {
		return "", fmt.Errorf("attribute offset outside %s", name)
	}
	end := location.Offset
	// A macro's name takes digits after its first character
	// (DEPRECATED_IN_MAC_OS_X_VERSION_10_0_AND_LATER).
	for end < len(source) && (source[end] >= 'a' && source[end] <= 'z' ||
		source[end] >= 'A' && source[end] <= 'Z' ||
		source[end] == '_' ||
		end > location.Offset && source[end] >= '0' && source[end] <= '9') {
		end++
	}
	for end < len(source) && (source[end] == ' ' || source[end] == '\t') {
		end++
	}
	if end < len(source) && source[end] == '(' {
		depth := 0
		quote := byte(0)
		for ; end < len(source); end++ {
			character := source[end]
			if quote != 0 {
				if character == '\\' {
					end++
					continue
				}
				if character == quote {
					quote = 0
				}
				continue
			}
			if character == '"' || character == '\'' {
				quote = character
				continue
			}
			if character == '(' {
				depth++
			}
			if character == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
		}
		if depth != 0 {
			return "", fmt.Errorf("unterminated attribute in %s", name)
		}
	}
	return string(source[location.Offset:end]), nil
}

// regionMacro is an availability macro written without arguments, its platforms in its name.
// The word may open the name (DEPRECATED_IN_MAC_OS_X_VERSION_10_1_AND_LATER).
var regionMacro = regexp.MustCompile(`^[A-Z0-9_]*?(AVAILABLE|DEPRECATED)[A-Z0-9_]*`)

// unavailableByName reports whether a macro like APPKIT_API_UNAVAILABLE_BEGIN_MACCATALYST makes its
// declarations unavailable on the platform being generated: the words after `UNAVAILABLE` name the
// platforms it removes. `AVAILABLE` and `DEPRECATED` regions keep them.
func (generator *generator) unavailableByName(macro string) bool {
	at := strings.Index(macro, "UNAVAILABLE")
	if at < 0 {
		return false
	}
	platform := generator.configuration.Platform
	for _, word := range strings.Split(strings.ToLower(macro[at+len("UNAVAILABLE"):]), "_") {
		if word == platform || platform == "macos" && word == "macosx" || platform == "visionos" && word == "xros" {
			return true
		}
	}
	return false
}

// attributes reads a declaration's Swift name and availability. gone says why the declaration
// isn't bound on the platform: "unavailable on macos", or "deprecated on macos", since Apple's
// deprecation is its "don't use" and the bindings leave those out (docs/apple.md), or "" when it is
// bound.
func (generator *generator) attributes(node *node) (swift string, refined bool, gone string, attributesError error) {
	unavailable, deprecated := false, false
	defer func() {
		switch {
		case unavailable:
			gone = "unavailable on " + generator.configuration.Platform
		case deprecated:
			gone = "deprecated on " + generator.configuration.Platform
		}
	}()
	for _, child := range node.Children {
		switch child.Kind {
		case "SwiftPrivateAttr":
			refined = true
		case "UnavailableAttr":
			unavailable = true
		case "DeprecatedAttr":
			// __attribute__((deprecated)), DEPRECATED_ATTRIBUTE: deprecated everywhere.
			deprecated = true
		case "SwiftNameAttr", "AvailabilityAttr":
			var text string
			text, attributesError = generator.text(child.Begin)
			if attributesError != nil {
				return
			}
			left := strings.IndexByte(text, '(')
			right := strings.LastIndexByte(text, ')')
			if (left < 0 || right <= left) && child.Kind == "AvailabilityAttr" && regionMacro.MatchString(text) {
				// A region's macro names its platforms instead of taking them:
				// APPKIT_API_UNAVAILABLE_BEGIN_MACCATALYST covers the declarations up to its `END`.
				if generator.unavailableByName(regionMacro.FindString(text)) {
					unavailable = true
				}
				deprecated = deprecated || generator.deprecatedByName(regionMacro.FindString(text))
				continue
			}
			if child.Kind == "AvailabilityAttr" {
				deprecated = deprecated || generator.deprecatedIn(text, child.Begin.File)
			}
			if left < 0 || right <= left {
				attributesError = fmt.Errorf("cannot read attribute %q", text)
				return
			}
			arguments := text[left+1 : right]
			if child.Kind == "SwiftNameAttr" {
				if strings.HasPrefix(arguments, "\"") {
					swift, attributesError = strconv.Unquote(arguments)
				} else {
					swift = strings.TrimSpace(arguments)
				}
			} else {
				upper := strings.ToUpper(text)
				if strings.Contains(upper, "UNAVAILABLE") {
					platform := generator.configuration.Platform
					for _, part := range strings.FieldsFunc(
						strings.ToLower(arguments),
						func(character rune) bool {
							return character == ',' ||
								character == ' ' ||
								character == '\t' ||
								character == '(' ||
								character == ')'
						},
					) {
						if part == platform ||
							platform == "macos" && part == "macosx" ||
							platform == "visionos" && part == "xros" {
							unavailable = true
						}
					}
				} else if strings.HasPrefix(text, "availability(") {
					unavailable = unavailable || generator.unavailableIn(text)
				} else if !strings.Contains(upper, "AVAILABLE") && !strings.Contains(upper, "DEPRECATED") {
					// A framework's own macro over availability (CoreGraphics'
					// SCREEN_CAPTURE_OBSOLETE(10.5,14.0,15.0)): expand it from its #define.
					expanded, found := generator.expandMacro(text, child.Begin.File)
					if !found || !strings.Contains(expanded, "availability(") {
						attributesError = fmt.Errorf("unrecognized availability attribute %q", text)
						return
					}
					unavailable = unavailable || generator.unavailableIn(expanded)
				}
			}
		}
	}
	return
}

// unavailableIn reads availability(platform, ...) clauses: a declaration is unavailable on this
// platform when its clause says unavailable or obsoleted, since every obsoleted version precedes
// the SDK being generated.
func (generator *generator) unavailableIn(text string) bool {
	platform := generator.configuration.Platform
	for rest := text; ; {
		at := strings.Index(rest, "availability(")
		if at < 0 {
			return false
		}
		rest = rest[at+len("availability("):]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			return false
		}
		clauses := strings.Split(rest[:end], ",")
		name := strings.TrimSpace(clauses[0])
		if name == platform || platform == "macos" && name == "macosx" || platform == "visionos" && name == "xros" {
			for _, clause := range clauses[1:] {
				clause = strings.Join(strings.Fields(clause), "")
				if clause == "unavailable" || strings.HasPrefix(clause, "obsoleted=") {
					return true
				}
			}
		}
		rest = rest[end:]
	}
}

// expandMacro expands one use of a function-like macro, `NAME(arguments)`, from its #define in the
// use's own header or any header of the frameworks being generated. It substitutes whole-word
// parameters and nothing else: enough for a framework's availability macros, which is all it's for.
func (generator *generator) expandMacro(use, file string) (string, bool) {
	left := strings.IndexByte(use, '(')
	if left <= 0 || !strings.HasSuffix(use, ")") {
		return "", false
	}
	name := use[:left]
	arguments := strings.Split(use[left+1:len(use)-1], ",")
	definition, compileError := regexp.Compile(
		`(?m)^[ \t]*#[ \t]*define[ \t]+` + regexp.QuoteMeta(name) + `\(([^)]*)\)((?:[^\n]*\\\n)*[^\n]*)`,
	)
	if compileError != nil {
		// Invariant: name enters the pattern through regexp.QuoteMeta, and the rest of it is a constant that compiles.
		panic(compileError)
	}
	files := []string{file}
	for _, framework := range generator.configuration.Frameworks {
		entries, readDirectoryError := os.ReadDir(framework.Headers)
		if readDirectoryError != nil {
			// A framework whose headers can't be listed is passed over, as a header that can't be read is below: the
			// use's own header is still searched, and a test's in-memory sources name directories not on disk.
			continue
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".h") {
				files = append(files, filepath.Join(framework.Headers, entry.Name()))
			}
		}
	}
	for _, candidate := range files {
		source, readSourceError := generator.configuration.ReadSource(candidate)
		if readSourceError != nil {
			continue
		}
		match := definition.FindSubmatch(source)
		if match == nil {
			continue
		}
		parameters := strings.Split(string(match[1]), ",")
		if len(parameters) != len(arguments) {
			return "", false
		}
		body := strings.ReplaceAll(string(match[2]), "\\\n", " ")
		for index, parameter := range parameters {
			word, compileError := regexp.Compile(`\b` + regexp.QuoteMeta(strings.TrimSpace(parameter)) + `\b`)
			if compileError != nil {
				// Invariant: the parameter enters the pattern through regexp.QuoteMeta, between two word boundaries.
				panic(compileError)
			}
			body = word.ReplaceAllLiteralString(body, strings.TrimSpace(arguments[index]))
		}
		return body, true
	}
	return "", false
}

func (generator *generator) description(
	node *node,
	kind naming.Kind,
	parent string,
) (naming.Declaration, string, error) {
	swift, refined, gone, attributesError := generator.attributes(node)
	return naming.Declaration{
		Kind:            kind,
		Name:            node.Name,
		Parent:          parent,
		Framework:       node.Framework,
		SwiftName:       swift,
		RefinedForSwift: refined,
	}, gone, attributesError
}
func (generator *generator) skipped(node *node, reason string) {
	path := "apple/" + strings.ToLower(node.Framework) + "/unsupported"
	generator.getModule(
		path,
	).comments = append(
		generator.getModule(path).comments,
		"// Skipped "+node.Name+": "+strings.ReplaceAll(reason, "\n", " ")+".",
	)
}
func enumValue(node *node) (string, bool) {
	if node.Kind == "ConstantExpr" && node.Value != "" {
		return node.Value, true
	}
	for _, child := range node.Children {
		if value, ok := enumValue(child); ok {
			return value, true
		}
	}
	if node.Kind == "IntegerLiteral" && node.Value != "" {
		return node.Value, true
	}
	return "", false
}
func (generator *generator) inventory() error {
	// Definitions are registered before references are mapped, regardless of
	// header order. Forward declarations never replace a complete declaration.
	for _, node := range generator.nodes {
		var kind naming.Kind
		switch node.Kind {
		case "ObjCInterfaceDecl", "ObjCProtocolDecl":
			if len(node.Children) == 0 {
				source, sourceRangeError := generator.sourceRange(node)
				if sourceRangeError != nil {
					return sourceRangeError
				}
				if !strings.Contains(source, "@end") {
					continue
				}
			}
			kind = naming.Class
			if node.Kind == "ObjCProtocolDecl" {
				kind = naming.Protocol
			}
		case "EnumDecl":
			if node.Name == "" {
				generator.skipped(node, "anonymous enum constants have no native load tag")
				continue
			}
			if len(children(node, "EnumConstantDecl")) == 0 {
				continue
			}
			kind = naming.Enum
			if has(node, "FlagEnumAttr") {
				kind = naming.OptionSet
			}
		case "RecordDecl":
			if node.Name == "" {
				generator.skipped(node, "anonymous structs have no bridge representation")
				continue
			}
			if !node.Complete {
				continue
			}
			if node.Tag == "union" {
				generator.skipped(node, "unions are not carried by the bridge")
				continue
			}
			kind = naming.Struct
		case "TypedefDecl":
			continue
		default:
			continue
		}
		declaration, gone, descriptionError := generator.description(node, kind, "")
		if descriptionError != nil {
			return descriptionError
		}
		if gone != "" {
			generator.skipped(node, gone)
			continue
		}
		key := node.Name
		if old := generator.types[key]; old != nil && old.declaration.Kind != declaration.Kind {
			// Swift's rule: a protocol that shares a class's name imports as
			// ...Protocol (NSObjectProtocol, NSAccessibilityElementProtocol), and both are kept.
			switch {
			case declaration.Kind == naming.Protocol && old.declaration.Kind == naming.Class:
				key = protocolKey(node.Name)
			case declaration.Kind == naming.Class && old.declaration.Kind == naming.Protocol:
				delete(generator.types, key)
				old.declaration.SwiftName = protocolSwiftName(old.declaration)
				renamed, nameError := naming.Name(old.declaration)
				if nameError != nil {
					return nameError
				}
				old.output = renamed
				generator.types[protocolKey(node.Name)] = old
			default:
				return fmt.Errorf("ambiguous type kind for %s; refusing to discard either declaration", node.Name)
			}
		}
		if key != node.Name {
			declaration.SwiftName = protocolSwiftName(declaration)
		}
		out, nameError := naming.Name(declaration)
		if nameError != nil {
			return nameError
		}
		if old := generator.types[key]; old != nil {
			if len(node.Children) <= len(old.node.Children) {
				continue
			}
		}
		generator.types[key] = &definition{
			node:        node,
			declaration: declaration,
			output:      out,
			options:     kind == naming.OptionSet,
		}
	}
	// Read every enumerator's evaluated value. Implicit values use the previous
	// evaluated value plus one, not a search for an arbitrary integer leaf.
	for _, name := range sortedKeys(generator.types) {
		def := generator.types[name]
		if def.declaration.Kind != naming.Enum && def.declaration.Kind != naming.OptionSet {
			continue
		}
		siblings := []naming.Enumerator{}
		for _, child := range children(def.node, "EnumConstantDecl") {
			swift, _, gone, attributesError := generator.attributes(child)
			if attributesError != nil {
				return attributesError
			}
			if strings.HasPrefix(gone, "deprecated") {
				// Listed, as every declaration left out for its deprecation is.
				child.Framework = def.node.Framework
				generator.skipped(child, gone)
			}
			siblings = append(siblings, naming.Enumerator{
				Name:        child.Name,
				SwiftName:   swift,
				Unavailable: gone != "",
				Deprecated:  has(child, "DeprecatedAttr"),
			})
		}
		next := big.NewInt(0)
		for index, child := range children(def.node, "EnumConstantDecl") {
			value, found := enumValue(child)
			if found {
				if _, ok := next.SetString(value, 0); !ok {
					return fmt.Errorf("invalid enum value %q", value)
				}
			}
			current := next.String()
			next.Add(next, big.NewInt(1))
			if siblings[index].Unavailable {
				continue
			}
			// An option set's bits are unsigned and may reach bit 63 (NSAlignRectFlipped); an
			// enumeration's values are signed.
			bound := ""
			if def.options {
				parsed, parseError := strconv.ParseUint(current, 10, 64)
				if parseError != nil {
					return fmt.Errorf(
						"%s: bridge option table requires unsigned 64-bit values: %w",
						child.Name,
						parseError,
					)
				}
				bound = strconv.FormatUint(parsed, 10)
			} else {
				parsed, parseError := strconv.ParseInt(current, 10, 64)
				if parseError != nil {
					return fmt.Errorf("%s: bridge enum table requires signed 64-bit values: %w", child.Name, parseError)
				}
				bound = strconv.FormatInt(parsed, 10)
			}
			kind := naming.EnumConstant
			if def.options {
				kind = naming.OptionConstant
			}
			declaration := naming.Declaration{
				Kind:            kind,
				Name:            child.Name,
				Parent:          def.node.Name,
				ParentSwiftName: def.output.SwiftName,
				Framework:       def.node.Framework,
				SwiftName:       siblings[index].SwiftName,
				Enumerators:     siblings,
			}
			out, nameError := naming.Name(declaration)
			if nameError != nil {
				return nameError
			}
			def.members = append(def.members, out.Name)
			def.values = append(def.values, bound)
			generator.declarations = append(generator.declarations, declaration)
		}
	}
	return nil
}

// protocolKey keys a protocol in the type table when a class holds its Objective-C name.
// It can't collide with a declaration's own name, which is always an identifier.
func protocolKey(name string) string { return "@protocol " + name }

// protocol finds the protocol written id<name>, under its own name or beside a class of that name.
func (generator *generator) protocol(name string) *definition {
	if def := generator.types[protocolKey(name)]; def != nil {
		return def
	}
	if def := generator.types[name]; def != nil && def.declaration.Kind == naming.Protocol {
		return def
	}
	return nil
}

// protocolSwiftName gives a protocol beside a same-named class Swift's imported name, unless
// the header already names it.
func protocolSwiftName(declaration naming.Declaration) string {
	if declaration.SwiftName != "" {
		return declaration.SwiftName
	}
	return declaration.Name + "Protocol"
}

func sortedKeys[T any](keyed map[string]T) []string {
	keys := make([]string, 0, len(keyed))
	for key := range keyed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func (generator *generator) native(writtenType writtenType, parent string, result bool) (nativeType, error) {
	spelled := cleanType(writtenType.Qual)
	desugared := cleanType(writtenType.Desugared)
	if desugared == "" {
		desugared = spelled
	}
	if desugared == spelled {
		switch spelled {
		case "NSInteger", "long long", "int64_t":
			desugared = "long"
		case "NSUInteger":
			desugared = "unsigned long"
		case "CGFloat":
			desugared = "double"
		}
	}
	mapped := nativeType{header: spelled, nullable: !strings.Contains(writtenType.Qual, "_Nonnull")}
	if strings.Contains(spelled, "^") {
		if result {
			return mapped, fmt.Errorf("block results are not carried by the bridge")
		}
		return generator.block(writtenType.Qual, parent)
	}
	if strings.ContainsAny(spelled, "[]") {
		return mapped, fmt.Errorf("C arrays are not carried by the bridge")
	}
	if strings.Contains(spelled, "(") || strings.Contains(desugared, "(") {
		return mapped, fmt.Errorf("function pointers are not carried by the bridge")
	}
	if strings.HasPrefix(spelled, "union ") || strings.HasPrefix(desugared, "union ") {
		return mapped, fmt.Errorf("unions are not carried by the bridge")
	}
	if spelled == "instancetype" {
		spelled = parent + " *"
		mapped.header = spelled
	}
	if spelled == "void" {
		mapped.tag = "void"
		mapped.adamic = "void"
		mapped.cType = "void"
		return mapped, nil
	}
	if spelled == "BOOL" {
		mapped.tag = "boolean"
		mapped.adamic = "boolean"
		mapped.cType = "BOOL"
		return mapped, nil
	}
	switch desugared {
	case "double":
		mapped.tag = "double"
		mapped.adamic = "number"
		mapped.cType = "double"
		return mapped, nil
	case "long", "long long":
		// long long is long's 64 bits on every Apple target the bridge builds for.
		mapped.tag = "integer"
		mapped.adamic = "number"
		mapped.cType = "long"
		return mapped, nil
	case "unsigned long", "unsigned long long":
		mapped.tag = "unsigned"
		mapped.adamic = "number"
		mapped.cType = "unsigned long"
		return mapped, nil
	}
	base := strings.TrimPrefix(spelled, "enum ")
	if def := generator.types[base]; def != nil && (def.declaration.Kind == naming.Enum || def.options) {
		underlying := cleanType(def.node.Underlying.Desugared)
		if underlying == "" {
			underlying = cleanType(def.node.Underlying.Qual)
		}
		if underlying == "NSInteger" {
			underlying = "long"
		}
		if underlying == "NSUInteger" {
			underlying = "unsigned long"
		}
		want := "long"
		tag := "enum"
		mapped.adamic = def.output.Name
		if def.options {
			want = "unsigned long"
			tag = "options"
			mapped.adamic = "readonly " + def.output.Name + "[]"
		}
		// An enumeration over NSUInteger crosses in the bridge's long, and an option set over
		// unsigned long long (NSEventMask) in its unsigned long: the same register and bits, since
		// every case's value is held by the check file.
		if underlying != want &&
			!(tag == "enum" && underlying == "unsigned long") &&
			!(tag == "options" && underlying == "unsigned long long") {
			return mapped, fmt.Errorf("enum width/sign %s cannot cross as %s", underlying, want)
		}
		if result {
			return mapped, fmt.Errorf("enumeration and option results are not carried by the bridge")
		}
		if len(def.members) == 0 {
			return mapped, fmt.Errorf("enum has no available cases")
		}
		pairs := []string{}
		for index, name := range def.members {
			pairs = append(pairs, strings.Trim(name, "'")+"="+def.values[index])
		}
		mapped.tag = tag + "(" + strings.Join(pairs, ",") + ")"
		mapped.cType = want
		mapped.reference = def
		return mapped, nil
	}
	if spelled == "CGRect" || spelled == "NSRect" || desugared == "struct CGRect" {
		if result {
			return mapped, fmt.Errorf("rectangle results are not carried by the bridge")
		}
		def := generator.types["CGRect"]
		if def == nil {
			return mapped, fmt.Errorf("CGRect definition not among generated headers")
		}
		mapped.tag = "rectangle"
		mapped.adamic = def.output.Name
		mapped.cType = "adamic_apple_rectangle"
		mapped.reference = def
		return mapped, nil
	}
	if spelled == "id" {
		// Any object: every object the bridge holds is an NSObject (FoundationObject).
		spelled = "NSObject *"
	}
	if spelled == "NSString *" {
		mapped.tag = "string"
		mapped.adamic = "string"
		mapped.cType = "id"
	} else {
		if strings.Count(spelled, "*") > 1 {
			return mapped, fmt.Errorf("pointer-to-pointer types are not carried by the bridge")
		}
		base = strings.TrimSpace(strings.TrimSuffix(spelled, "*"))
		def := generator.types[base]
		if strings.HasPrefix(base, "id<") {
			def = generator.protocol(strings.TrimSuffix(strings.TrimPrefix(base, "id<"), ">"))
		}
		if def == nil || def.declaration.Kind != naming.Class && def.declaration.Kind != naming.Protocol {
			return mapped, fmt.Errorf("unsupported or unbound native type %q", writtenType.Qual)
		}
		if !strings.HasSuffix(spelled, "*") && !strings.HasPrefix(spelled, "id<") {
			return mapped, fmt.Errorf("object type needs a pointer")
		}
		mapped.tag = "object"
		mapped.adamic = def.output.Name
		mapped.cType = "id"
		mapped.reference = def
	}
	if mapped.nullable {
		mapped.tag += "?"
		mapped.adamic += " | undefined"
	}
	return mapped, nil
}

// block maps a block parameter, a closure Apple calls with the values its parameters list:
// void (^)(NSData * _Nullable, NSURLResponse * _Nullable, NSError * _Nullable) is
// block(object?,object?,object?). Its parameters are named argument1 onward until blockNames
// reads the header's names.
func (generator *generator) block(written, parent string) (nativeType, error) {
	mapped := nativeType{header: cleanType(written), cType: "id"}
	caret := strings.Index(written, "(^")
	close := strings.Index(written[caret:], ")")
	if caret < 0 || close < 0 {
		return mapped, fmt.Errorf("unreadable block type %q", written)
	}
	if returned := withoutAttributes(cleanType(written[:caret])); returned != "void" {
		return mapped, fmt.Errorf("blocks returning %s are not carried by the bridge", returned)
	}
	list := strings.TrimSpace(written[caret+close+1:])
	if !strings.HasPrefix(list, "(") || !strings.HasSuffix(list, ")") {
		return mapped, fmt.Errorf("unreadable block parameters %q", written)
	}
	tags, types := []string{}, []string{}
	for index, parameter := range splitTopLevel(list[1 : len(list)-1]) {
		if cleanType(parameter) == "void" && index == 0 {
			break
		}
		member, nativeError := generator.native(writtenType{Qual: parameter}, parent, false)
		if nativeError != nil {
			return mapped, fmt.Errorf("block parameter: %w", nativeError)
		}
		switch {
		case member.tag == "void", member.tag == "action", member.tag == "rectangle", strings.HasPrefix(
			member.tag,
			"block(",
		), strings.HasPrefix(member.tag, "enum("), strings.HasPrefix(member.tag, "options("):
			return mapped, fmt.Errorf("a block can't take a %s yet", member.tag)
		}
		mapped.members = append(mapped.members, member)
		tags = append(tags, member.tag)
		types = append(types, fmt.Sprintf("argument%d: %s", index+1, member.adamic))
	}
	mapped.tag = "block(" + strings.Join(tags, ",") + ")"
	mapped.adamic = "(" + strings.Join(types, ", ") + ") => void"
	return mapped, nil
}

// attributeGroup is one __attribute__((...)) group.
var attributeGroup = regexp.MustCompile(`__attribute__\(\([^)]*(?:\([^)]*\)[^)]*)*\)\)`)

// macroWord is a macro that spells an attribute, a word in capitals with an underscore in it.
var macroWord = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_[A-Z0-9_]*$`)

// withoutAttributes drops what only annotates a type: __attribute__((...)) groups, and the macros
// that spell them (NS_SWIFT_SENDABLE void is a void).
func withoutAttributes(text string) string {
	stripped := attributeGroup.ReplaceAllString(text, " ")
	words := []string{}
	for _, word := range strings.Fields(stripped) {
		if !macroWord.MatchString(word) {
			words = append(words, word)
		}
	}
	return strings.Join(words, " ")
}

// splitTopLevel splits a parameter list at the commas outside any parentheses or angle brackets.
func splitTopLevel(list string) []string {
	parts, depth, start := []string{}, 0, 0
	for index, character := range list {
		switch character {
		case '(', '<':
			depth++
		case ')', '>':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(list[start:index]))
				start = index + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(list[start:]))
}

// identifierPattern is a parameter name a header may write.
var identifierPattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

// blockNames gives a block's closure type the parameter names its header wrote
// (completionHandler:(void (^)(NSData *data, NSURLResponse *response, NSError *error))), where
// it wrote them.
func blockNames(native nativeType, source string) nativeType {
	// The caret may follow an attribute: (void (NS_SWIFT_SENDABLE ^)(NSData *data, ...)).
	caret := strings.Index(source, "^")
	if caret < 0 || len(native.members) == 0 {
		return native
	}
	close := strings.Index(source[caret:], ")")
	rest := strings.TrimSpace(source[caret+close+1:])
	if !strings.HasPrefix(rest, "(") {
		return native
	}
	// The list ends at its own closing parenthesis, not the parameter's after it
	// (length))completionHandler).
	end, depth := -1, 0
	for index, character := range rest {
		if character == '(' {
			depth++
		} else if character == ')' {
			depth--
			if depth == 0 {
				end = index
				break
			}
		}
	}
	if end < 0 {
		return native
	}
	written := splitTopLevel(rest[1:end])
	if len(written) != len(native.members) {
		return native
	}
	types := []string{}
	for index, member := range native.members {
		name := fmt.Sprintf("argument%d", index+1)
		words := strings.FieldsFunc(
			written[index],
			func(character rune) bool { return character == ' ' || character == '*' || character == '\t' },
		)
		if len(words) > 1 {
			last := words[len(words)-1]
			if identifierPattern.MatchString(last) && !strings.HasPrefix(last, "_") && last != "const" {
				name = last
			}
		}
		types = append(types, name+": "+member.adamic)
	}
	native.adamic = "(" + strings.Join(types, ", ") + ") => void"
	return native
}

func (generator *generator) sourceRange(node *node) (string, error) {
	if !node.Begin.Valid || !node.End.Valid || node.Begin.File != node.End.File {
		return "", nil
	}
	name, absolutePathError := filepath.Abs(node.Begin.File)
	if absolutePathError != nil {
		return "", absolutePathError
	}
	source, ok := generator.sources[name]
	if !ok {
		var readSourceError error
		source, readSourceError = generator.configuration.ReadSource(name)
		if readSourceError != nil {
			return "", readSourceError
		}
		generator.sources[name] = source
	}
	end := node.End.Offset + node.End.Length
	if node.Begin.Offset < 0 || end < node.Begin.Offset || end > len(source) {
		return "", fmt.Errorf("source range outside %s", name)
	}
	return string(source[node.Begin.Offset:end]), nil
}

// JSON omits protocol @optional state. Read markers before the member, outside
// comments and strings, rather than promising an optional method is present.
func (generator *generator) protocolOptional(owner, member *node) (bool, error) {
	source, sourceRangeError := generator.sourceRange(owner)
	if sourceRangeError != nil {
		return false, sourceRangeError
	}
	offset := member.Begin.Offset - owner.Begin.Offset
	if !member.Begin.Valid || member.Begin.File != owner.Begin.File || offset < 0 || offset > len(source) {
		return false, fmt.Errorf("cannot recover protocol optionality for %s", member.Name)
	}
	text := []byte(source[:offset])
	for index := 0; index < len(text); {
		if index+1 < len(text) && text[index] == '/' && text[index+1] == '/' {
			for index < len(text) && text[index] != '\n' {
				text[index] = ' '
				index++
			}
			continue
		}
		if index+1 < len(text) && text[index] == '/' && text[index+1] == '*' {
			text[index], text[index+1] = ' ', ' '
			index += 2
			for index < len(text) {
				if index+1 < len(text) && text[index] == '*' && text[index+1] == '/' {
					text[index], text[index+1] = ' ', ' '
					index += 2
					break
				}
				text[index] = ' '
				index++
			}
			continue
		}
		if text[index] == '"' || text[index] == '\'' {
			quote := text[index]
			text[index] = ' '
			index++
			for index < len(text) {
				character := text[index]
				text[index] = ' '
				index++
				if character == '\\' && index < len(text) {
					text[index] = ' '
					index++
					continue
				}
				if character == quote {
					break
				}
			}
			continue
		}
		index++
	}
	optional := strings.LastIndex(string(text), "@optional")
	required := strings.LastIndex(string(text), "@required")
	return optional > required, nil
}
