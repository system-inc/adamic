package generate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/internal/apple/naming"
)

func (generator *generator) build() (Output, error) {
	if inventoryError := generator.inventory(); inventoryError != nil {
		return Output{}, inventoryError
	}
	for _, name := range sortedKeys(generator.types) {
		def := generator.types[name]
		module := generator.getModule(def.output.Module)
		switch def.declaration.Kind {
		case naming.Enum, naming.OptionSet:
			if len(def.members) > 0 {
				generator.declarations = append(generator.declarations, def.declaration)
				module.declarations = append(module.declarations, fmt.Sprintf(
					"\t/** %s */\n\texport type %s = %s;\n",
					name,
					def.output.Name,
					strings.Join(def.members, " | "),
				))
			}
		case naming.Struct:
			if name == "CGRect" {
				generator.declarations = append(generator.declarations, def.declaration)
				module.declarations = append(module.declarations, "\t/** CGRect */\n\texport interface "+
					def.output.Name+
					" {\n\t\treadonly x: number;\n\t\treadonly y: number;\n\t\treadonly width: number;\n\t\treadonly height: number;\n\t}\n")
			} else {
				module.comments = append(module.comments, "// Skipped "+name+": only CGRect structs cross the bridge.")
			}
		case naming.Class, naming.Protocol:
			if emitDefinitionError := generator.emitDefinition(def); emitDefinitionError != nil {
				return Output{}, emitDefinitionError
			}
		}
	}
	for _, node := range generator.nodes {
		switch node.Kind {
		case "ObjCCategoryDecl":
			// Category methods are emitted while visiting their owning class.
			if generator.types[node.Interface.Name] == nil {
				generator.skipped(node, "category owner is not bound")
			}
		case "FunctionDecl":
			if emitFunctionError := generator.emitFunction(node); emitFunctionError != nil {
				return Output{}, emitFunctionError
			}
		case "VarDecl":
			generator.skipped(node, "global constants have no native load tag yet")
		case "TypedefDecl":
			aliased := cleanType(node.Type.Qual)
			if generator.types[node.Name] == nil &&
				aliased != "double" &&
				aliased != "long" &&
				aliased != "unsigned long" &&
				aliased != "signed char" {
				generator.skipped(node, "typedef alias has no independent bridge representation")
			}
		}
	}
	if generator.importError != nil {
		return Output{}, generator.importError
	}
	if _, buildError := naming.Build(generator.declarations); buildError != nil {
		return Output{}, fmt.Errorf("binding surface: %w", buildError)
	}
	output := Output{}
	for _, path := range sortedKeys(generator.modules) {
		module := generator.modules[path]
		var content strings.Builder
		content.WriteString("// Generated from Objective-C declaration facts. Do not edit.\n")
		sort.Strings(module.comments)
		for _, comment := range module.comments {
			content.WriteString(comment + "\n")
		}
		content.WriteString("\ndeclare module '" + path + "' {\n")
		for _, name := range sortedKeys(module.imports) {
			content.WriteString("\timport type { " + name + " } from '" + module.imports[name] + "';\n")
		}
		if len(module.imports) > 0 {
			content.WriteByte('\n')
		}
		sort.Strings(module.declarations)
		for index, declaration := range module.declarations {
			if index > 0 {
				content.WriteByte('\n')
			}
			content.WriteString(declaration)
		}
		content.WriteString("}\n")
		output.Files = append(
			output.Files,
			File{Path: strings.TrimPrefix(path, "apple/") + ".d.ts", Content: []byte(content.String())},
		)
	}
	check, emitCheckError := generator.emitCheck()
	if emitCheckError != nil {
		return Output{}, emitCheckError
	}
	output.Check = []byte(check)
	output.Leaves = generator.leaves()
	output.Holds = generator.holdsTable
	return output, nil
}

// emitDefinition writes a class or protocol once, its superclass first.
//
// Mutates: def marks it emitted, the generator's own record on its definition that it was written once, which a
// subclass reads to know its ancestors' members are settled.
func (generator *generator) emitDefinition(def *definition) error {
	if def.emitted {
		return nil
	}
	def.emitted = true
	if parent := generator.types[def.node.Super.Name]; parent != nil && def.declaration.Kind == naming.Class {
		if emitDefinitionError := generator.emitDefinition(parent); emitDefinitionError != nil {
			return emitDefinitionError
		}
	}
	generator.declarations = append(generator.declarations, def.declaration)
	body, emitClassError := generator.emitClass(def)
	if emitClassError != nil {
		return emitClassError
	}
	module := generator.getModule(def.output.Module)
	module.declarations = append(module.declarations, body)
	return nil
}

// taken is every name a method of this staticness may not take: properties, its own or inherited,
// and inherited methods none of which it overrides.
func taken(def *definition, static bool, selector string) []string {
	names := []string{}
	for name, members := range def.surface[static] {
		overrides := false
		for _, existing := range members {
			overrides = overrides || !existing.property && existing.selector == selector
		}
		if !overrides {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
func doc(original string, tags []string, indent string) string {
	text := indent + "/**\n" + indent + " * " + original + "\n"
	for _, tag := range tags {
		text += indent + " * @objc " + tag + "\n"
	}
	return text + indent + " */\n"
}

// propertyNames is every property def declares, then its superclass's, up its chain of bound superclasses, each
// class read once.
func (generator *generator) propertyNames(def *definition) []string {
	seen := map[string]bool{}
	var names []string
	for current := def; current != nil && !seen[current.node.Name]; current = generator.types[current.node.Super.Name] {
		seen[current.node.Name] = true
		for _, child := range children(current.node, "ObjCPropertyDecl") {
			names = append(names, child.Name)
		}
	}
	return names
}

// emitClass writes a class or protocol's declaration and gives back its text.
//
// Mutates: def sets its surface, every member the class has by Adamic name, which its subclasses read when they are
// written after it.
func (generator *generator) emitClass(def *definition) (string, error) {
	module := generator.getModule(def.output.Module)
	protocol := def.declaration.Kind == naming.Protocol
	nodes := append([]*node{}, def.node.Children...)
	for _, category := range generator.nodes {
		if !protocol && category.Kind == "ObjCCategoryDecl" && category.Interface.Name == def.node.Name {
			// A category on the root class is an informal protocol (NSURLClient's
			// url(_:resourceDataDidBecomeAvailable:)): methods a delegate may implement, declared
			// on NSObject for the compiler, not methods NSObject has.
			if def.node.Name == "NSObject" {
				module.comments = append(
					module.comments,
					"// Skipped category "+category.Name+": an informal protocol on NSObject, not its own methods.",
				)
				continue
			}
			_, _, gone, attributesError := generator.attributes(category)
			if attributesError != nil {
				return "", attributesError
			}
			if gone != "" {
				module.comments = append(module.comments, "// Skipped category "+category.Name+": "+gone+".")
				continue
			}
			for _, member := range category.Children {
				member.Framework = def.node.Framework
				nodes = append(nodes, member)
			}
		}
	}
	for _, child := range nodes {
		child.Framework = def.node.Framework
	}
	// Clang synthesizes implicit property accessors. Explicit getter/setter pairs
	// without @property are also combined, with both selectors in the tag.
	properties := children(def.node, "ObjCPropertyDecl")
	for _, child := range nodes {
		if child.Kind != "ObjCPropertyDecl" || containsNode(properties, child) {
			continue
		}
		// A category may declare a property the class already has (NSSlider's vertical, readwrite in
		// the class, readonly in NSSliderVerticalGetter): the class's declaration stands unless the
		// category's widens it to readwrite.
		redeclared := false
		for index, existing := range properties {
			if existing.Name == child.Name && existing.ClassProperty == child.ClassProperty {
				redeclared = true
				if existing.Readonly && !child.Readonly {
					properties[index] = child
				}
			}
		}
		if !redeclared {
			properties = append(properties, child)
		}
	}
	accessors := map[string]bool{}
	for _, property := range properties {
		getter, setter := propertySelectors(property)
		accessors[getter] = true
		if setter != "" {
			accessors[setter] = true
		}
	}
	for _, getter := range nodes {
		if getter.Kind != "ObjCMethodDecl" ||
			getter.Implicit ||
			len(children(getter, "ParmVarDecl")) != 0 ||
			getter.Result.Qual == "void" ||
			accessors[getter.Name] ||
			getter.Name == "" {
			continue
		}
		setterName := "set" + strings.ToUpper(getter.Name[:1]) + getter.Name[1:] + ":"
		for _, setter := range nodes {
			parameters := children(setter, "ParmVarDecl")
			if setter.Kind == "ObjCMethodDecl" &&
				!setter.Implicit &&
				setter.Name == setterName &&
				setter.Instance == getter.Instance &&
				setter.Result.Qual == "void" &&
				len(parameters) == 1 &&
				cleanType(parameters[0].Type.Qual) == cleanType(getter.Result.Qual) {
				if protocol {
					getterOptional, protocolOptionalError := generator.protocolOptional(def.node, getter)
					if protocolOptionalError != nil {
						return "", protocolOptionalError
					}
					setterOptional, protocolOptionalError := generator.protocolOptional(def.node, setter)
					if protocolOptionalError != nil {
						return "", protocolOptionalError
					}
					if getterOptional || setterOptional {
						continue
					}
				}
				property := &node{
					Begin:         getter.Begin,
					End:           getter.End,
					Location:      getter.Location,
					Kind:          "ObjCPropertyDecl",
					Name:          getter.Name,
					Framework:     def.node.Framework,
					Type:          getter.Result,
					Getter:        reference{Name: getter.Name},
					Setter:        reference{Name: setter.Name},
					ClassProperty: !getter.Instance,
					Children:      append(append([]*node{}, getter.Children...), setter.Children...),
				}
				properties = append(properties, property)
				accessors[getter.Name] = true
				accessors[setter.Name] = true
				break
			}
		}
	}
	// Swift's rule: a factory method imported as an initializer gives way to a real initializer
	// of the same shape (+[NSAffineTransform transform] beside -init).
	initializers := map[string]bool{}
	for _, child := range nodes {
		if child.Kind == "ObjCMethodDecl" &&
			child.Instance &&
			!child.Implicit &&
			!accessors[child.Name] &&
			!child.SetterOnly {
			_, out, _, _, reason, callableError := generator.callable(
				child,
				naming.InstanceMethod,
				def.node.Name,
				def.declaration.SwiftName,
				nil,
				nil,
			)
			if callableError == nil && reason == "" && out.Arguments.Constructor {
				initializers[naming.Shape(out.Arguments)] = true
			}
		}
	}
	// A property whose getter's result can't cross but whose setter can (NSView's frame, a
	// rectangle) is offered as its setter, setFrame(frame), Objective-C's own spelling.
	if !protocol {
		for _, property := range properties {
			_, setter := propertySelectors(property)
			if _, nativeError := generator.native(
				property.Type,
				def.node.Name,
				true,
			); nativeError == nil || setter == "" {
				continue
			}
			if _, nativeError := generator.native(property.Type, def.node.Name, false); nativeError != nil {
				continue
			}
			attributes := []*node{}
			for _, child := range property.Children {
				if strings.HasSuffix(child.Kind, "Attr") {
					attributes = append(attributes, child)
				}
			}
			parameter := &node{
				Kind:      "ParmVarDecl",
				Name:      property.Name,
				Type:      property.Type,
				Begin:     property.Begin,
				End:       property.End,
				Location:  property.Location,
				Framework: def.node.Framework,
			}
			nodes = append(nodes, &node{
				Kind:       "ObjCMethodDecl",
				Name:       setter,
				Instance:   !property.ClassProperty,
				Begin:      property.Begin,
				End:        property.End,
				Location:   property.Location,
				Framework:  def.node.Framework,
				Result:     writtenType{Qual: "void"},
				Children:   append(attributes, parameter),
				SetterOnly: true,
			})
		}
	}
	members := []string{}
	constructor := false
	// A class sees its ancestors' members, already written: their properties and methods are names
	// its own give way to or reconcile with.
	inherited := map[bool]map[string][]member{false: {}, true: {}}
	def.surface = map[bool]map[string][]member{false: {}, true: {}}
	if parent := generator.types[def.node.Super.Name]; parent != nil && !protocol && parent.emitted {
		for _, static := range []bool{false, true} {
			for name, entries := range parent.surface[static] {
				inherited[static][name] = entries
				def.surface[static][name] = entries
			}
		}
	}
	for _, property := range properties {
		text, entry, name, emitPropertyError := generator.emitProperty(
			def,
			property,
			protocol,
			inherited[property.ClassProperty],
		)
		if emitPropertyError != nil {
			return "", emitPropertyError
		}
		if text != "" {
			members = append(members, text)
			def.surface[property.ClassProperty][name] = []member{entry}
		}
	}
	// Swift's conflict rule: methods whose shortened names collide keep their words, each of them
	// whose name omission changed (addObject: beside add:, both add(_:) once Object is dropped).
	shortened := map[string][]*node{}
	own := map[bool]map[string][]member{false: {}, true: {}}
	for _, child := range nodes {
		if child.Kind != "ObjCMethodDecl" || child.Implicit || accessors[child.Name] && !child.SetterOnly {
			continue
		}
		key, ok := generator.methodKey(def, child, taken(def, !child.Instance, child.Name))
		if ok {
			shortened[key] = append(shortened[key], child)
		}
	}
	for _, key := range sortedKeys(shortened) {
		if len(shortened[key]) < 2 {
			continue
		}
		for _, child := range shortened[key] {
			child.KeepNeedlessWords = true
			if kept, _ := generator.methodKey(def, child, taken(def, !child.Instance, child.Name)); kept == key {
				child.KeepNeedlessWords = false
			}
		}
	}
	var implemented map[*node]string
	if protocol {
		implemented = generator.protocolNames(def, nodes, accessors)
	}
	for _, child := range nodes {
		if child.Kind != "ObjCMethodDecl" || child.Implicit || accessors[child.Name] && !child.SetterOnly {
			continue
		}
		if protocol {
			text, emitProtocolMethodError := generator.emitProtocolMethod(def, child, implemented[child])
			if emitProtocolMethodError != nil {
				return "", emitProtocolMethodError
			}
			if text != "" {
				members = append(members, text)
			}
			continue
		}
		text, entry, name, isConstructor, emitMethodError := generator.emitMethod(
			def,
			child,
			initializers,
			taken(def, !child.Instance, child.Name),
			inherited[!child.Instance],
		)
		if emitMethodError != nil {
			return "", emitMethodError
		}
		if text != "" {
			members = append(members, text)
			constructor = constructor || isConstructor
			if !isConstructor {
				own[!child.Instance][name] = append(own[!child.Instance][name], entry)
			}
		}
	}
	// A method name the class shares with an ancestor's is one overload set: the class re-declares
	// the inherited overloads it doesn't override (NSStackView's remove(view) beside NSView's
	// four), which send the ancestor's selector, as the class inherits them.
	for _, static := range []bool{false, true} {
		for _, name := range sortedKeys(own[static]) {
			entries := own[static][name]
			for _, existing := range inherited[static][name] {
				overridden := existing.property
				for _, entry := range entries {
					overridden = overridden || entry.selector == existing.selector
				}
				if !overridden {
					members = append(members, existing.text)
					for _, reference := range existing.references {
						generator.addImport(module, def.output.Module, reference)
					}
					entries = append(entries, existing)
				}
			}
			def.surface[static][name] = entries
		}
	}
	sortMembers(members)
	var text strings.Builder
	if protocol {
		text.WriteString(doc(def.node.Name, []string{"protocol " + def.node.Name}, "\t"))
		text.WriteString("\texport interface " + def.output.Name + " {\n")
	} else {
		text.WriteString(doc(def.node.Name, []string{"class " + def.node.Name}, "\t"))
		text.WriteString("\texport class " + def.output.Name)
		if parent := generator.types[def.node.Super.Name]; parent != nil {
			generator.addImport(module, def.output.Module, parent)
			text.WriteString(" extends " + parent.output.Name)
		}
		text.WriteString(" {\n")
		if !constructor {
			visibility := "private"
			for _, candidate := range generator.types {
				if candidate.node.Super.Name == def.node.Name {
					visibility = "protected"
				}
			}
			text.WriteString("\t\t" + visibility + " constructor();\n")
		}
	}
	for _, member := range members {
		text.WriteByte('\n')
		text.WriteString(member)
	}
	text.WriteString("\t}\n")
	return text.String(), nil
}

// sortMembers orders a class's members by name, and a name's overloads by most fields first:
// tsc types a closure's parameters from the first overload it tries, so the one that takes the
// closure (dataTask({ with, completionHandler })) comes before the one that doesn't.
func sortMembers(members []string) {
	key := func(member string) (string, int) {
		lines := strings.Split(strings.TrimRight(member, "\n"), "\n")
		declaration := strings.TrimSpace(lines[len(lines)-1])
		for _, prefix := range []string{"static ", "readonly "} {
			declaration = strings.TrimPrefix(declaration, prefix)
		}
		name := declaration
		if end := strings.IndexAny(declaration, "(:"); end >= 0 {
			name = declaration[:end]
		}
		return name, strings.Count(declaration, ": ")
	}
	sort.SliceStable(members, func(leftIndex, rightIndex int) bool {
		left, leftFields := key(members[leftIndex])
		right, rightFields := key(members[rightIndex])
		if left != right {
			return left < right
		}
		if leftFields != rightFields {
			return leftFields > rightFields
		}
		return members[leftIndex] < members[rightIndex]
	})
}

// methodKey is a method's slot and shape as it would be emitted, static and instance apart.
func (generator *generator) methodKey(owner *definition, node *node, values []string) (string, bool) {
	kind := naming.InstanceMethod
	if !node.Instance {
		kind = naming.ClassMethod
	}
	_, out, _, _, reason, callableError := generator.callable(
		node,
		kind,
		owner.node.Name,
		owner.declaration.SwiftName,
		generator.propertyNames(owner),
		values,
	)
	if callableError != nil || reason != "" {
		return "", false
	}
	return fmt.Sprintf("%t %s%s", node.Instance, out.Name, naming.Shape(out.Arguments)), true
}

func containsNode(nodes []*node, node *node) bool {
	for _, other := range nodes {
		if node == other {
			return true
		}
	}
	return false
}
func propertySelectors(node *node) (string, string) {
	getter := node.Getter.Name
	if getter == "" {
		getter = node.Name
	}
	setter := node.Setter.Name
	if setter == "" && !node.Readonly {
		setter = "set" + strings.ToUpper(node.Name[:1]) + node.Name[1:] + ":"
	}
	return getter, setter
}
func (generator *generator) emitProperty(
	owner *definition,
	node *node,
	protocol bool,
	inherited map[string][]member,
) (string, member, string, error) {
	declaration, gone, descriptionError := generator.description(node, naming.Property, owner.node.Name)
	declaration.ParentSwiftName = owner.declaration.SwiftName
	declaration.ClassProperty = node.ClassProperty
	if descriptionError != nil {
		return "", member{}, "", descriptionError
	}
	module := generator.getModule(owner.output.Module)
	skip := func(reason string) {
		module.comments = append(module.comments, "// Skipped "+owner.node.Name+"."+node.Name+": "+reason+".")
	}
	if gone != "" {
		skip(gone)
		return "", member{}, "", nil
	}
	if protocol {
		optional, protocolOptionalError := generator.protocolOptional(owner.node, node)
		if protocolOptionalError != nil {
			return "", member{}, "", protocolOptionalError
		}
		if optional {
			skip("optional protocol properties are not proven present")
			return "", member{}, "", nil
		}
	}
	native, nativeError := generator.native(node.Type, owner.node.Name, true)
	if nativeError != nil {
		skip(nativeError.Error())
		return "", member{}, "", nil
	}
	getter, setter := propertySelectors(node)
	declaration.Getter = getter
	declaration.Setter = setter
	declaration.Result = naming.Type{
		Spelling:    namingSpelling(node.Type, native),
		Object:      native.cType == "id",
		Framework:   referenceFramework(native, node.Framework),
		Nullability: naming.Nonnull,
	}
	out, nameError := naming.Name(declaration)
	if nameError != nil {
		// One member the naming layer can't name yet is left out with its reason; a collision
		// between names that were given stays fatal in naming.Build.
		skip("no Adamic name yet: " + nameError.Error())
		return "", member{}, "", nil
	}
	// A property an ancestor already has stands as the ancestor declared it when this one disagrees:
	// NSMatrix's selectedCell, a method in NSControl, or NSSavePanel's title, nullable where
	// NSWindow's isn't. The ancestor's declaration sends the same getter.
	for _, existing := range inherited[out.Name] {
		if !existing.property {
			skip("an ancestor declares " + out.Name + " as a method, which stands")
			return "", member{}, "", nil
		}
		if existing.adamic != native.adamic {
			skip("an ancestor declares " + out.Name + " as " + existing.adamic + ", which stands")
			return "", member{}, "", nil
		}
	}
	generator.declarations = append(generator.declarations, declaration)
	for _, reference := range native.references() {
		generator.addImport(module, owner.output.Module, reference)
	}
	tags := []string{"get " + getter + " -> " + native.tag}
	prefix := ""
	if node.ClassProperty {
		prefix = "static "
		if protocol {
			skip("class protocol properties have no receiver class")
			return "", member{}, "", nil
		}
	}
	readonly := ""
	if setter == "" {
		readonly = "readonly "
	} else {
		tags = append(tags, "set "+setter+" "+native.tag)
	}
	original := methodOriginal(owner.node.Name, getter, !node.ClassProperty)
	generator.checks = append(
		generator.checks,
		checkCall{owner: owner, selector: getter, instance: !node.ClassProperty, result: native},
	)
	if setter != "" {
		original += ", " + methodOriginal(owner.node.Name, setter, !node.ClassProperty)
		generator.checks = append(generator.checks, checkCall{
			owner:      owner,
			selector:   setter,
			instance:   !node.ClassProperty,
			parameters: []nativeType{native},
			result:     nativeType{tag: "void", cType: "void", header: "void"},
		})
	}
	return doc(original, tags, "\t\t") +
		"\t\t" +
		prefix +
		readonly +
		out.Name +
		": " +
		native.adamic +
		";\n", member{selector: getter, property: true, adamic: native.adamic}, out.Name, nil
}
func methodOriginal(parent, selector string, instance bool) string {
	prefix := "+"
	if instance {
		prefix = "-"
	}
	return prefix + "[" + parent + " " + selector + "]"
}

// parentSwiftName is the owner's explicit imported name, which tells a protocol's members from
// those of a class sharing its Objective-C name.
func (generator *generator) callable(
	node *node,
	kind naming.Kind,
	parent, parentSwiftName string,
	properties, values []string,
) (naming.Declaration, naming.Output, []nativeType, nativeType, string, error) {
	declaration, gone, descriptionError := generator.description(node, kind, parent)
	declaration.ParentSwiftName = parentSwiftName
	if descriptionError != nil {
		return declaration, naming.Output{}, nil, nativeType{}, "", descriptionError
	}
	if gone != "" {
		return declaration, naming.Output{}, nil, nativeType{}, gone, nil
	}
	if kind != naming.CFunction &&
		(node.Name == "retain" || node.Name == "release" || node.Name == "autorelease" || node.Name == "dealloc") {
		return declaration, naming.Output{}, nil, nativeType{},
			"manual reference-count messages bypass Adamic ownership", nil
	}
	if kind == naming.ClassMethod && (node.Name == "initialize" || node.Name == "load") {
		return declaration, naming.Output{}, nil, nativeType{}, "the runtime sends this message itself, once", nil
	}
	if node.Variadic {
		return declaration, naming.Output{}, nil, nativeType{},
			"variadic declarations are not carried by the bridge", nil
	}
	var natives []nativeType
	parameters := children(node, "ParmVarDecl")
	for index := 0; index < len(parameters); index++ {
		parameter := parameters[index]
		// A target and its action (buttonWithTitle:target:action:) are one closure, which the
		// bridge hands Apple as both: an object that calls it, and the selector it answers.
		if cleanType(parameter.Type.Qual) == "id" &&
			index+1 < len(parameters) &&
			cleanType(parameters[index+1].Type.Qual) == "SEL" {
			natives = append(
				natives,
				nativeType{hidden: true, cType: "id", header: "id"},
				nativeType{tag: "action", adamic: "() => void", cType: "id", header: "SEL"},
			)
			declaration.Parameters = append(declaration.Parameters,
				naming.Parameter{
					Name: parameter.Name,
					Type: naming.Type{Spelling: "id", Nullability: naming.Nonnull, Framework: node.Framework},
				},
				naming.Parameter{
					Name: parameters[index+1].Name,
					Type: naming.Type{Spelling: "SEL", Nullability: naming.Nonnull, Framework: node.Framework},
				})
			index++
			continue
		}
		if has(parameter, "NSConsumedAttr") || has(parameter, "CFConsumedAttr") {
			return declaration, naming.Output{}, nil, nativeType{},
				"consumed parameters cannot use the bridge's borrowed arguments", nil
		}
		source, sourceError := generator.sourceRange(parameter)
		if sourceError != nil {
			return declaration, naming.Output{}, nil, nativeType{}, "", sourceError
		}
		if strings.Contains(source, "[") {
			return declaration, naming.Output{}, nil, nativeType{}, "C arrays are not carried by the bridge", nil
		}
		native, nativeError := generator.native(parameter.Type, parent, false)
		if nativeError != nil {
			return declaration, naming.Output{}, nil, nativeType{}, nativeError.Error(), nil
		}
		parameterType := naming.Type{
			Spelling:    namingSpelling(parameter.Type, native),
			Object:      native.cType == "id",
			Nullability: naming.Nonnull,
			Framework:   referenceFramework(native, node.Framework),
		}
		if strings.HasPrefix(native.tag, "block(") {
			native = blockNames(native, source)
			// The naming layer reads a block as a function of what it's handed.
			function := &naming.FunctionType{Result: naming.Type{Spelling: "void"}}
			for _, member := range native.members {
				function.Parameters = append(function.Parameters, naming.Type{
					Spelling:    member.header,
					Object:      member.cType == "id",
					Nullability: naming.Nonnull,
					Framework:   referenceFramework(member, node.Framework),
				})
			}
			parameterType = naming.Type{
				Spelling:    "",
				Function:    function,
				Nullability: naming.Nonnull,
				Framework:   node.Framework,
			}
		}
		natives = append(natives, native)
		declaration.Parameters = append(
			declaration.Parameters,
			naming.Parameter{Name: parameter.Name, Type: parameterType},
		)
	}
	result, nativeError := generator.native(node.Result, parent, true)
	if nativeError != nil {
		return declaration, naming.Output{}, nil, nativeType{}, nativeError.Error(), nil
	}
	declaration.Result = naming.Type{
		Spelling:    namingSpelling(node.Result, result),
		Object:      result.cType == "id",
		Framework:   referenceFramework(result, node.Framework),
		Nullability: naming.Nonnull,
	}
	declaration.PropertyNames = properties
	declaration.TakenNames = values
	declaration.KeepNeedlessWords = node.KeepNeedlessWords
	out, nameError := naming.Name(declaration)
	if nameError != nil {
		return declaration, out, nil, result, "no Adamic name yet: " + nameError.Error(), nil
	}
	return declaration, out, natives, result, "", nil
}
func signature(out naming.Output, natives []nativeType) (string, string) {
	parameters := []string{}
	sources := make([]string, len(natives))
	// A target an action carries is no argument of its own; its action's source stands for both.
	for _, argument := range out.Arguments.Positional {
		if natives[argument.Index].hidden {
			continue
		}
		sources[argument.Index] = fmt.Sprintf("%d:%s", len(parameters), natives[argument.Index].tag)
		parameters = append(parameters, argument.Name+": "+natives[argument.Index].adamic)
	}
	visible := 0
	for _, argument := range out.Arguments.Options {
		if !natives[argument.Index].hidden {
			visible++
		}
	}
	if visible > 0 {
		fields := []string{}
		position := len(parameters)
		for _, argument := range out.Arguments.Options {
			if natives[argument.Index].hidden {
				continue
			}
			fields = append(fields, "readonly "+argument.Name+": "+natives[argument.Index].adamic)
			sources[argument.Index] = fmt.Sprintf("%d.%s:%s", position, argument.Name, natives[argument.Index].tag)
		}
		optionsName := "options"
		for _, argument := range out.Arguments.Positional {
			if argument.Name == optionsName {
				optionsName = "argumentOptions"
			}
		}
		parameters = append(parameters, optionsName+": { "+strings.Join(fields, "; ")+" }")
	}
	written := []string{}
	for _, source := range sources {
		if source != "" {
			written = append(written, source)
		}
	}
	suffix := ""
	if len(written) > 0 {
		suffix = " " + strings.Join(written, " ")
	}
	return strings.Join(parameters, ", "), suffix
}
func (generator *generator) emitMethod(
	owner *definition,
	node *node,
	initializers map[string]bool,
	values []string,
	inherited map[string][]member,
) (string, member, string, bool, error) {
	kind := naming.InstanceMethod
	if !node.Instance {
		kind = naming.ClassMethod
	}
	declaration, out, natives, result, reason, callableError := generator.callable(
		node,
		kind,
		owner.node.Name,
		owner.declaration.SwiftName,
		generator.propertyNames(owner),
		values,
	)
	if callableError != nil {
		return "", member{}, "", false, callableError
	}
	module := generator.getModule(owner.output.Module)
	if reason != "" {
		module.comments = append(
			module.comments,
			"// Skipped "+methodOriginal(owner.node.Name, node.Name, node.Instance)+": "+reason+".",
		)
		return "", member{}, "", false, nil
	}
	constructor := out.Arguments.Constructor
	if constructor && !node.Instance && initializers[naming.Shape(out.Arguments)] {
		module.comments = append(module.comments, "// Skipped "+
			methodOriginal(owner.node.Name, node.Name, false)+
			": an initializer of the same shape is the constructor.")
		return "", member{}, "", false, nil
	}
	if has(node, "NSConsumesSelfAttr") && !constructor {
		module.comments = append(
			module.comments,
			"// Skipped "+node.Name+": a consumed receiver cannot be passed borrowed.",
		)
		return "", member{}, "", false, nil
	}
	for _, existing := range inherited[out.Name] {
		// +[NSCalendarDate distantFuture] beside NSDate's class property: the ancestor's stands.
		if existing.property && !constructor {
			module.comments = append(module.comments, "// Skipped "+
				methodOriginal(owner.node.Name, node.Name, node.Instance)+
				": an ancestor declares "+
				out.Name+
				" as a property, which stands.")
			return "", member{}, "", false, nil
		}
	}
	generator.declarations = append(generator.declarations, declaration)
	for _, native := range append(append([]nativeType{}, natives...), result) {
		for _, reference := range native.references() {
			generator.addImport(module, owner.output.Module, reference)
		}
	}
	parameters, sources := signature(out, natives)
	tagKind := "method"
	prefix := ""
	if !node.Instance {
		tagKind = "static"
		prefix = "static "
	}
	returns := " -> " + result.tag
	if constructor && node.Instance {
		tagKind = "init"
		returns = ""
	}
	if !constructor &&
		result.cType == "id" &&
		(has(node, "NSReturnsRetainedAttr") || retainedFamily(node.Name) && !has(node, "NSReturnsNotRetainedAttr")) {
		returns = " -> new " + result.tag
	}
	tag := tagKind + " " + node.Name + sources + returns
	generator.checks = append(
		generator.checks,
		checkCall{owner: owner, selector: node.Name, instance: node.Instance, parameters: natives, result: result},
	)
	generator.bound[methodOriginal(owner.node.Name, node.Name, node.Instance)] = true
	text := doc(methodOriginal(owner.node.Name, node.Name, node.Instance), []string{tag}, "\t\t")
	if constructor {
		text += "\t\tconstructor(" + parameters + ");\n"
	} else {
		text += "\t\t" + prefix + out.Name + "(" + parameters + "): " + result.adamic + ";\n"
	}
	references := []*definition{}
	for _, native := range append(append([]nativeType{}, natives...), result) {
		references = append(references, native.references()...)
	}
	return text, member{selector: node.Name, text: text, references: references}, out.Name, constructor, nil
}
func retainedFamily(selector string) bool {
	for _, family := range []string{"alloc", "new", "copy", "mutableCopy"} {
		if strings.HasPrefix(selector, family) &&
			(len(selector) == len(family) || selector[len(family)] < 'a' || selector[len(family)] > 'z') {
			return true
		}
	}
	return false
}
func (generator *generator) emitFunction(node *node) error {
	functionType := node.Type.Qual
	left := strings.IndexByte(functionType, '(')
	if left < 0 {
		generator.skipped(node, "cannot recover C function result")
		return nil
	}
	// callable reads a result from its node, and clang spells a function's only inside its type, so callable gets a
	// copy with the result recovered, and the parsed node stays as clang wrote it.
	withResult := *node
	withResult.Result = writtenType{Qual: strings.TrimSpace(functionType[:left])}
	declaration, out, natives, result, reason, callableError := generator.callable(
		&withResult,
		naming.CFunction,
		"",
		"",
		nil,
		nil,
	)
	if callableError != nil {
		return callableError
	}
	if reason != "" {
		generator.skipped(node, reason)
		return nil
	}
	generator.declarations = append(generator.declarations, declaration)
	module := generator.getModule(out.Module)
	for _, native := range append(append([]nativeType{}, natives...), result) {
		for _, reference := range native.references() {
			generator.addImport(module, out.Module, reference)
		}
	}
	parameters, sources := signature(out, natives)
	returns := " -> " + result.tag
	if result.cType == "id" && has(node, "NSReturnsRetainedAttr") {
		returns = " -> new " + result.tag
	}
	module.declarations = append(
		module.declarations,
		doc(node.Name, []string{"function " + node.Name + sources + returns}, "\t")+
			"\texport function "+
			out.Name+
			"("+
			parameters+
			"): "+
			result.adamic+
			";\n",
	)
	generator.checks = append(
		generator.checks,
		checkCall{selector: node.Name, parameters: natives, result: result, function: true},
	)
	return nil
}

// namingSpelling is the written type the naming layer reads for omission, except that references
// to protocols and rectangle aliases use their established concrete spelling.
func namingSpelling(written writtenType, native nativeType) string {
	spelling := cleanType(written.Qual)
	if strings.HasPrefix(spelling, "id<") && native.reference != nil {
		spelling = native.reference.node.Name + " *"
	}
	if native.tag == "rectangle" {
		spelling = "CGRect"
	}
	if native.reference != nil && (native.reference.declaration.Kind == naming.Enum || native.reference.options) {
		spelling = native.reference.node.Name
	}
	return spelling
}

func referenceFramework(native nativeType, fallback string) string {
	if native.reference != nil && native.reference.node.Framework != "" {
		return native.reference.node.Framework
	}
	return fallback
}
