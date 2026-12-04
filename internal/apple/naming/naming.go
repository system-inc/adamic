// Package naming assigns Apple declarations stable Adamic names without an SDK.
// Name handles one declaration; Build validates the complete export surface before
// a generator emits anything. Never emit a surface that Build rejects.
package naming

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type Kind string

const (
	Class          Kind = "class"
	Protocol       Kind = "protocol"
	Category       Kind = "category"
	InstanceMethod Kind = "instance-method"
	ClassMethod    Kind = "class-method"
	Property       Kind = "property"
	Enum           Kind = "enum"
	EnumConstant   Kind = "enum-constant"
	OptionSet      Kind = "option-set"
	OptionConstant Kind = "option-constant"
	Struct         Kind = "struct"
	StructField    Kind = "struct-field"
	CFunction      Kind = "c-function"
	Constant       Kind = "constant"
	Typedef        Kind = "typedef"
)

type Nullability string

const (
	Unspecified Nullability = ""
	Nonnull     Nullability = "nonnull"
	Nullable    Nullability = "nullable"
)

// Type records the written spelling, not an Adamic or Swift spelling. Element
// supplies a lightweight generic collection's element type for word omission.
// OptionCases supplies the option set's complete literal domain.
type Type struct {
	Framework   string // declaring framework for reserved global type names
	Spelling    string
	Nullability Nullability
	Element     string
	OptionCases []string
	Object      bool          // clang says this written pointer points to an Objective-C object
	Reference   bool          // pointer-like typedef, known from clang, even without a written star
	Function    *FunctionType // block/function type facts, without parsing C declarators
}
type FunctionType struct {
	Parameters []Type
	Result     Type
}
type Parameter struct {
	Name string
	Type Type
	// DefaultArgument is Swift's inferred default-argument fact. The generator
	// must supply it when applicable; nullability alone does not imply a default.
	DefaultArgument bool
}
type Enumerator struct {
	Name        string
	SwiftName   string
	Unavailable bool
	Deprecated  bool
}

// Parent is the original lexical parent, including an enum's owning class when
// nested. ParentSwiftName is its imported name when API notes rename it.
type Declaration struct {
	Kind            Kind
	Name            string
	Parent          string
	ParentSwiftName string
	Framework       string
	Parameters      []Parameter
	Result          Type
	SwiftName       string       // NS_SWIFT_NAME, exactly as written.
	ApiName         string       `json:"APIName"` // effective SDK API-note/CF-bridge name, if there is no SwiftName.
	RefinedForSwift bool         // NS_REFINED_FOR_SWIFT; retained, never silently hidden.
	Enumerators     []Enumerator // all siblings, required for inferred case names
	PropertyNames   []string     // includes inherited properties, for omission protection
	// TakenNames are names this member may not take, of the same staticness: the owner's and its
	// ancestors' properties, and inherited methods it doesn't override. A method whose name would be
	// one of them gives way (see foldFirstLabel).
	TakenNames    []string
	ClassProperty bool // a property of the class, not its instances (@property (class))
	// KeepNeedlessWords is Swift's conflict rule: a method whose omitted name would collide with
	// a sibling's keeps its words (NSArrayController's addObject: beside add:).
	KeepNeedlessWords bool
	Getter            string // a property's getter selector, including a `BOOL` is-prefixed getter
	Setter            string
	// AccessorProperty joins getter/setter declarations to a property. Such
	// accessors are emitted through the property, not independently by Build.
	AccessorProperty string
}

type Argument struct {
	Index      int // original Objective-C parameter index, for marshalling
	SwiftLabel string
	Name       string
	Type       string
}
type Layout struct {
	Constructor bool
	Positional  []Argument
	Options     []Argument // one trailing object, in original parameter order
}
type Output struct {
	Name            string
	Module          string
	Original        string
	SwiftName       string
	RefinedForSwift bool
	Type            string
	Arguments       *Layout
	Getter          string
	Setter          string
}

func isType(kind Kind) bool {
	switch kind {
	case Class, Protocol, Category, Enum, OptionSet, Struct, Typedef:
		return true
	}
	return false
}
func isCallable(kind Kind) bool {
	return kind == InstanceMethod || kind == ClassMethod || kind == CFunction
}
func isCase(kind Kind) bool { return kind == EnumConstant || kind == OptionConstant }

// Name applies the ordered rules. Errors mean that the generator needs more
// header facts or that this declaration cannot be represented safely yet.
func Name(declaration Declaration) (Output, error) {
	switch declaration.Kind {
	case Class, Protocol, Category, InstanceMethod, ClassMethod, Property, Enum, EnumConstant, OptionSet,
		OptionConstant, Struct, StructField, CFunction, Constant, Typedef:
	default:
		return Output{}, fmt.Errorf("unknown declaration kind %q", declaration.Kind)
	}
	if !identifier(declaration.Framework) || declaration.Name == "" {
		return Output{}, fmt.Errorf("missing or invalid framework/name")
	}
	if (declaration.Kind == InstanceMethod ||
		declaration.Kind == ClassMethod ||
		declaration.Kind == Property ||
		declaration.Kind == StructField ||
		declaration.Kind == Category ||
		isCase(declaration.Kind)) && declaration.Parent == "" {
		return Output{}, fmt.Errorf("%s %q needs a parent", declaration.Kind, declaration.Name)
	}
	for _, context := range []string{declaration.Parent, exportContext(declaration)} {
		if context != "" {
			for _, component := range strings.Split(context, ".") {
				if !identifier(component) {
					return Output{}, fmt.Errorf("invalid parent/context %q", context)
				}
			}
		}
	}
	if !isCallable(declaration.Kind) && !identifier(declaration.Name) {
		return Output{}, fmt.Errorf("invalid declaration name %q", declaration.Name)
	}
	swift, base, labels, swiftNameError := swiftName(declaration)
	if swiftNameError != nil {
		return Output{}, swiftNameError
	}
	result := Output{
		Original:        declaration.Name,
		SwiftName:       swift,
		RefinedForSwift: declaration.RefinedForSwift,
		Getter:          declaration.Getter,
		Setter:          declaration.Setter,
	}
	result.Name = normalize(base, isType(declaration.Kind) || isCase(declaration.Kind))
	if isType(declaration.Kind) {
		result.Name = typeName(base, declaration.Framework)
	}
	if result.Name == "" {
		return Output{}, fmt.Errorf("empty imported name for %q", declaration.Name)
	}
	if isCase(declaration.Kind) {
		result.Name = "'" + result.Name + "'"
	}
	owner := exportContext(declaration)
	if owner == "" {
		owner = base
	}
	// Nested types live in their lexical owner's module; their exported name is
	// still the terminal component. The enclosing type owns its members too.
	owner = strings.Split(owner, ".")[0]
	result.Module = "apple/" +
		strings.ToLower(declaration.Framework) +
		"/" +
		kebab(typeName(owner, declaration.Framework))
	if isCallable(declaration.Kind) && declaration.AccessorProperty == "" {
		layout := &Layout{Constructor: strings.TrimPrefix(base, "__") == "init"}
		if layout.Constructor {
			result.Name = "constructor"
		}
		keys := map[string]bool{}
		for index, parameter := range declaration.Parameters {
			parameterType, mapTypeError := MapType(parameter.Type)
			if mapTypeError != nil {
				return Output{}, fmt.Errorf("%s parameter %d: %w", declaration.Name, index, mapTypeError)
			}
			label := labels[index]
			key := normalize(label, false)
			if label == "_" {
				key = normalize(parameter.Name, false)
				if key == "" {
					key = fmt.Sprintf("argument%d", index+1)
				}
			}
			argument := Argument{Index: index, SwiftLabel: label, Name: key, Type: parameterType}
			if (index == 0 && label == "_") || declaration.Kind == CFunction {
				layout.Positional = append(layout.Positional, argument)
			} else {
				if label == "_" {
					return Output{}, fmt.Errorf(
						"%s: later unlabeled argument %d cannot key an options object",
						declaration.Name,
						index,
					)
				}
				if !identifier(key) || keys[key] {
					return Output{}, fmt.Errorf("%s: duplicate or invalid options key %q", declaration.Name, key)
				}
				keys[key] = true
				layout.Options = append(layout.Options, argument)
			}
		}
		result.Arguments = layout
		if (declaration.Kind == InstanceMethod || declaration.Kind == ClassMethod) &&
			!layout.Constructor &&
			contains(declaration.TakenNames, result.Name) {
			if len(layout.Options) > 0 {
				result = foldFirstLabel(result, declaration)
			} else if !declaration.KeepNeedlessWords {
				// With no label to fold, Swift's conflict rule: keep the words omission dropped,
				// when that frees the name (NSControl's drawCell: beside NSView's drawRect:, both
				// draw(_:) once their types' words are dropped).
				kept := declaration
				kept.KeepNeedlessWords = true
				if named, nameError := Name(kept); nameError == nil && !contains(declaration.TakenNames, named.Name) {
					return named, nil
				}
			}
		}
	}
	if declaration.Result.Spelling != "" {
		resultType := declaration.Result
		if resultType.Spelling == "instancetype" {
			resultType.Spelling = declaration.Parent + " *"
			resultType.Object = true
			resultType.Framework = declaration.Framework
		}
		var mapTypeError error
		result.Type, mapTypeError = MapType(resultType)
		if mapTypeError != nil {
			return Output{}, mapTypeError
		}
	}
	return result, nil
}

// foldFirstLabel renames a method that would take a name already taken: Swift tells
// abbreviation(for:) from the property abbreviation, and NSMatrix's cell(atRow:column:) from
// NSControl's cell, by their labels, and a class member can't, so the
// first label joins the name and its argument becomes positional, Objective-C's own reading
// (abbreviationForDate: is abbreviationFor(date), isValidDateInCalendar: is isValidDateIn(calendar)).
// It returns the folded output and its own layout, leaving result's as they were.
func foldFirstLabel(result Output, declaration Declaration) Output {
	folded := result
	first := result.Arguments.Options[0]
	folded.Name += normalize(first.SwiftLabel, true)
	first.Name = normalize(declaration.Parameters[first.Index].Name, false)
	if first.Name == "" {
		first.Name = fmt.Sprintf("argument%d", first.Index+1)
	}
	folded.Arguments = &Layout{
		Constructor: result.Arguments.Constructor,
		Positional:  append(slices.Clone(result.Arguments.Positional), first),
		Options:     slices.Clone(result.Arguments.Options[1:]),
	}
	return folded
}
func contains(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

// MapType refuses unknown pointer shapes rather than claiming they are objects.
// Unspecified reference nullability is deliberately nullable. Scalar values
// cannot be null unless explicitly marked nullable.
func MapType(written Type) (string, error) {
	if written.Nullability != Unspecified && written.Nullability != Nonnull && written.Nullability != Nullable {
		return "", fmt.Errorf("invalid nullability %q", written.Nullability)
	}
	text := strings.TrimSpace(written.Spelling)
	for _, qualifier := range []string{"const ", "volatile ", "_Nonnull", "_Nullable", "__nonnull", "__nullable"} {
		text = strings.TrimSpace(strings.ReplaceAll(text, qualifier, ""))
	}
	if written.Function != nil {
		arguments := make([]string, len(written.Function.Parameters))
		for index, parameter := range written.Function.Parameters {
			mapped, mapTypeError := MapType(parameter)
			if mapTypeError != nil {
				return "", mapTypeError
			}
			arguments[index] = fmt.Sprintf("argument%d: %s", index+1, mapped)
		}
		result, mapTypeError := MapType(written.Function.Result)
		if mapTypeError != nil {
			return "", mapTypeError
		}
		name := "(" + strings.Join(arguments, ", ") + ") => " + result
		if written.Nullability != Nonnull {
			name = "(" + name + ") | null"
		}
		return name, nil
	}
	pointer := strings.Contains(text, "*")
	base := strings.TrimSpace(strings.TrimSuffix(text, "*"))
	var name string
	switch base {
	case "CGFloat", "NSInteger", "NSUInteger", "double", "float", "int", "unsigned int", "long", "unsigned long",
		"long long", "unsigned long long", "int64_t", "uint64_t", "short", "unsigned short", "size_t":
		name = "number"
	case "BOOL", "bool", "_Bool":
		name = "boolean"
	case "void":
		name = "void"
	case "id":
		name = "unknown"
		written.Reference = true
	case "instancetype":
		return "", fmt.Errorf("instancetype needs a resolved concrete object type")
	case "NSString":
		if !pointer {
			return "", fmt.Errorf("NSString needs an object pointer")
		}
		name = "string"
	default:
		if !identifier(base) {
			return "", fmt.Errorf("unsupported type spelling %q", written.Spelling)
		}
		if pointer && !written.Object {
			return "", fmt.Errorf("unknown object pointer %q", written.Spelling)
		}
		name = typeName(base, written.Framework)
	}
	if pointer && (name == "number" || name == "boolean" || name == "void") {
		return "", fmt.Errorf("unsupported scalar pointer %q", written.Spelling)
	}
	if len(written.OptionCases) > 0 {
		if pointer {
			return "", fmt.Errorf("option set cannot be a pointer")
		}
		literals := make([]string, len(written.OptionCases))
		seen := map[string]bool{}
		for index, optionCase := range written.OptionCases {
			normalized := normalize(optionCase, true)
			if !identifier(normalized) || seen[normalized] {
				return "", fmt.Errorf("empty or colliding option literal %q", optionCase)
			}
			seen[normalized] = true
			literals[index] = "'" + normalized + "'"
		}
		name = "readonly (" + strings.Join(literals, " | ") + ")[]"
	}
	if name != "void" &&
		(written.Nullability == Nullable || ((pointer || written.Reference) && written.Nullability == Unspecified)) {
		name += " | null"
	}
	return name, nil
}

func identifier(text string) bool {
	if text == "" {
		return false
	}
	for index, character := range []byte(text) {
		if !(upper(character) || lower(character) || character == '_' || (index > 0 && digit(character))) {
			return false
		}
	}
	return true
}

// Surface is a checked bijection of qualified names, not unqualified names.
// The identity includes method kind, so +foo and -foo are different originals,
// while the export key intentionally does not: Adamic has one member namespace.
type Surface struct {
	Forward map[string]Output
	Reverse map[string]string
}

// A parent's imported name joins its original one, so a protocol's members stay apart from
// those of a class sharing its Objective-C name (NSAccessibilityElement and its protocol).
func Identity(declaration Declaration) string {
	parent := declaration.Parent
	if declaration.ParentSwiftName != "" {
		parent += "/" + declaration.ParentSwiftName
	}
	kind := string(declaration.Kind)
	if declaration.ClassProperty {
		kind = "class-" + kind
	}
	return kind + ":" + declaration.Framework + ":" + parent + ":" + declaration.Name
}

// A callable's key carries its argument shape, so overloads that a call tells apart by its
// arguments (initWithLabel:itemSearchDelegate: and initWithRotorType:itemSearchDelegate:, both
// constructors) are separate exports, while two of one shape still collide.
func ExportKey(declaration Declaration, output Output) string {
	return memberKey(declaration, output) + Shape(output.Arguments)
}

// memberKey names a member's slot without its shape: static and instance members are apart, as
// in a class, and only callables may share a slot, as overloads.
func memberKey(declaration Declaration, output Output) string {
	scope := ""
	if !isType(declaration.Kind) && exportContext(declaration) != "" {
		scope = typeName(exportContext(declaration), declaration.Framework) + "."
		if declaration.Kind == ClassMethod || declaration.ClassProperty {
			scope += "static "
		}
	}
	return output.Module + "#" + scope + output.Name
}

// Shape is a callable's argument shape: positional types, then the options object's sorted fields.
func Shape(layout *Layout) string {
	if layout == nil {
		return ""
	}
	parts := []string{}
	for _, argument := range layout.Positional {
		parts = append(parts, argument.Type)
	}
	options := []string{}
	for _, argument := range layout.Options {
		options = append(options, argument.Name+": "+argument.Type)
	}
	sort.Strings(options)
	if len(options) > 0 {
		parts = append(parts, "{ "+strings.Join(options, "; ")+" }")
	}
	return "(" + strings.Join(parts, ", ") + ")"
}
func explicitName(declaration Declaration) string {
	if declaration.SwiftName != "" {
		return declaration.SwiftName
	}
	return declaration.ApiName
}
func exportContext(declaration Declaration) string {
	name := strings.Split(explicitName(declaration), "(")[0]
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[:dot]
	}
	return parentName(declaration)
}
func Build(declarations []Declaration) (Surface, error) {
	surface := Surface{Forward: map[string]Output{}, Reverse: map[string]string{}}
	// Each slot holds one value member, or callables only, whose shapes then tell them apart.
	slots := map[string]string{}
	// Every problem is reported at once, sorted, so a whole SDK's collisions show in one run and
	// the report never depends on encounter order.
	problems := []string{}
	for _, declaration := range declarations {
		if declaration.AccessorProperty != "" {
			return Surface{}, fmt.Errorf(
				"describe accessor %s through its property, with Getter and Setter",
				declaration.Name,
			)
		}
		output, nameError := Name(declaration)
		if nameError != nil {
			return Surface{}, nameError
		}
		original, key := Identity(declaration), ExportKey(declaration, output)
		if _, exists := surface.Forward[original]; exists {
			problems = append(problems, "duplicate original "+original)
			continue
		}
		if other, exists := surface.Reverse[key]; exists {
			problems = append(problems, fmt.Sprintf("collision at %s between %s", key, pair(other, original)))
			continue
		}
		slot := memberKey(declaration, output)
		if other, exists := slots[slot]; exists &&
			(output.Arguments == nil || surface.Forward[other].Arguments == nil) {
			problems = append(problems, fmt.Sprintf("collision at %s between %s", slot, pair(other, original)))
			continue
		}
		slots[slot] = original
		surface.Forward[original] = output
		surface.Reverse[key] = original
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return Surface{}, fmt.Errorf("%d naming problems:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	return surface, nil
}

// pair names two colliding originals in sorted order.
func pair(left, right string) string {
	if right < left {
		return right + " and " + left
	}
	return left + " and " + right
}
