// state_copy generates typed copies of lowering-owned mutable state for the overlay.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/progress/census/latent/declared"
)

type generator struct {
	irTypes   map[string]ast.Expr
	types     map[string]ast.Expr
	needed    map[string]bool
	sortedMap *ast.TypeSpec
	positions *token.FileSet
	// The unexported fields of exported IR structs, as Type.field, each one named in irPrivateFields.
	privateIrFields []string
}

// How both latent copies treat each unexported field of an exported IR struct. latentCopyIR copies an IR
// value by reflection, which can't write an unexported field, so every such field is named here with what the
// copy does instead, and loadGenerator refuses one that isn't (#fwbnwn3: methodTables arrived Oct 20 and every
// full-mode unit that copied a Program panicked on it until this table existed).
type privateIrField int

const (
	// privateNil: a cache a census never fills; the copy accepts it only nil, and refuses a populated one.
	privateNil privateIrField = iota
	// privateEmpty: a cache the IR rebuilds from exported fields when it's nil; the copy starts it empty.
	privateEmpty
	// privateShared: an identity compared by pointer; the copy shares the owning pointer, whose value nothing
	// writes after it's built, rather than making a struct it can't give that identity.
	privateShared
)

var irPrivateFields = map[string]privateIrField{
	"Program.argumentFacts":       privateNil,    // Backend-only derivation; a census must not populate it.
	"Program.methodTables":        privateEmpty,  // Rebuilt from the copied method declarations.
	"BoundaryStringTable.indexes": privateEmpty,  // Rebuilt from copied Values.
	"GeneratedType.identity":      privateShared, // Immutable owner identity, compared by pointer.
}

// Audited program facts and scoped AST identities are listed. Every unlisted field keeps the normal
// typed unit snapshot; adding a lowering field does not require a carry decision.
// Maps remain owned copies in each unit and statement snapshot.
// bindGetters is an ordinary owned unit memo, not a carried program fact.
type loweringFieldPolicy uint8

const (
	programFact loweringFieldPolicy = iota + 1
	scopedAstIdentity
	scopedUnitState
	speculativeState // Snapshot-owned state; not carried between different program IRs.
)

var loweringFieldPolicies = map[string]loweringFieldPolicy{
	"inspectorRequireKnown":     programFact,
	"inspectorRequirePresent":   programFact,
	"inspectorSkippedContracts": speculativeState, // Map and paired IR indices roll back together.
	// Adamic.md#shapes.optional-widening-end-state's relation views (#0b9xqhh). The refusal pass records the entries,
	// and a snapshot owns its copy: never carried into another program's lowering, whose refusal pass records its own.
	"relationViews": speculativeState,
	// The views a lowering took roll back with the IR that lowering built, so a rolled-back view leaves its
	// entry untaken and checkRelationViewsTaken refuses it unless a surviving lowering views it again.
	"relationViewsTaken": speculativeState,
	// Rule C's held writes and the statements lowering lowered (#5qx6qv4) roll back with the IR a lowering
	// built, so a rolled-back statement's mark goes with the IR it made, and a held write a rolled-back view met
	// goes with that view. Carrying either into another program's lowering would stop it at a write its own IR
	// never made.
	"sourceSlotPending": speculativeState,
	"loweredStatements": speculativeState,
	// The census's verdict on each overload of a function declaration's set, a memo of the program alone
	// (censusOverloads, #4czdn4q). A snapshot owns its copy, which the typed copier makes like any map of
	// declarations, its errors shared values nothing writes, as viewSiteJudged's are. A rolled-back lowering
	// that judged a set leaves it to be judged again, the same way.
	"overloadVerdicts": speculativeState,
	// The calls the gate let through, which checkOverloadVerdictCalls reads after lowering. They roll back
	// with the IR a lowering built, so a rolled-back call is judged again where it's lowered again.
	"overloadVerdictCalls": speculativeState,
	// The enumerations checkEnumerationReachViews holds (#1atvfp5) roll back with the IR that lowered them, and
	// are never carried into another program's lowering, whose views they don't judge.
	"enumerationReachSites": speculativeState,
	// The Array.isArray sites whose arms checkArrayArmViews holds (#9z2ksv7) roll back with the IR that built
	// them, and are never carried into another program's lowering, whose views they don't judge.
	"arrayArmSites": speculativeState,
	// The calls with a spread through a function value checkClosureSpreadLayouts judges (#wzr4atz) roll back with
	// the IR that made them, and are never carried into another program's lowering, whose target sets they don't
	// name. Each holds its call's IR, deep-copied as any IR the lowering holds.
	"closureSpreadSites": speculativeState,
	// Scoped to one optionalIntrinsic invocation; snapshots preserve its immutable AST identity.
	// It is not a carried program fact.
	"optionalReceiverCall": scopedAstIdentity,
	// Scoped binding: AST identities stay shared; the Read and use counter copy by value.
	"optionalReceiverBinding": scopedUnitState,
	// Contextual omission facts are program-only; installations and snapshots own their map.
	"omittedOptionals":           programFact,
	"entriesRecords":             programFact,
	"entriesProgramRecords":      programFact,
	"entriesProgramRecordsKnown": programFact,
}

func printed(node ast.Node) string {
	var buffer bytes.Buffer
	if nodeError := format.Node(&buffer, token.NewFileSet(), node); nodeError != nil {
		// Invariant: every node printed here came from parser.ParseFile, which format.Node prints whole, into a
		// bytes.Buffer, whose writes never fail.
		panic(nodeError)
	}
	return buffer.String()
}
func (generator *generator) copy(expression ast.Expr, value string) (string, error) {
	switch typed := expression.(type) {
	case *ast.Ident:
		if _, ok := generator.types[typed.Name].(*ast.StructType); ok {
			generator.needed[typed.Name] = true
			return "latentCopy_" + typed.Name + "(" + value + ", seen)", nil
		}
		if underlying, ok := generator.types[typed.Name]; ok {
			switch underlying := underlying.(type) {
			case *ast.ArrayType:
				if generator.fixedArrayCopiesByValue(underlying) {
					return value, nil
				}
				return "", errors.New(
					"state copy: mutable named container " + typed.Name + " requires an explicit copier",
				)
			case *ast.MapType:
				return "", errors.New(
					"state copy: mutable named container " + typed.Name + " requires an explicit copier",
				)
			}
		}
		return value, nil
	case *ast.SelectorExpr:
		if printed(typed.X) == "ir" {
			return "latentCopyIR(" + value + ", seen)", nil
		}
		if printed(typed.X) != "ast" && printed(typed.X) != "checker" {
			return "", errors.New("state copy: foreign state type " + printed(typed) + " requires an explicit copier")
		}
		return value, nil
	case *ast.StarExpr:
		// The opaque mapper belongs to the checker; copying its empty facade loses identity.
		if printed(typed.X) == "typeMapper" {
			return value, nil
		}
		if name, ok := typed.X.(*ast.Ident); ok {
			if _, ok := generator.types[name.Name].(*ast.StructType); ok {
				generator.needed[name.Name] = true
				return "latentCopyPointer_" + name.Name + "(" + value + ", seen)", nil
			}
		}
		if name, ok := typed.X.(*ast.SelectorExpr); ok && printed(name.X) == "ir" {
			return "latentCopyIR(" + value + ", seen)", nil
		}
		if name, ok := typed.X.(*ast.SelectorExpr); ok &&
			(printed(name.X) == "ast" || printed(name.X) == "checker" || printed(name) == "load.Program") {
			return value, nil
		}
		return "", errors.New(
			"state copy: foreign or unrecognized pointer " + printed(typed) + " requires an explicit copier",
		)
	case *ast.ArrayType:
		if typed.Len != nil {
			if generator.fixedArrayCopiesByValue(typed) {
				return value, nil
			}
			return "", errors.New("state copy: fixed array " + printed(typed) + " requires an explicit copier")
		}
		ty := printed(typed)
		element, copyError := generator.copy(typed.Elt, "item")
		if copyError != nil {
			return "", copyError
		}
		return "func(value " +
			ty +
			") " +
			ty +
			" {if value==nil{return nil}; result:=make(" +
			ty +
			",len(value)); for i,item:=range value {result[i]=" +
			element +
			"}; return result}(" +
			value +
			")", nil
	case *ast.MapType:
		ty := printed(typed)
		return generator.copyMap(ty, typed.Key, typed.Value, value)
	case *ast.IndexListExpr:
		selector, ok := typed.X.(*ast.SelectorExpr)
		if ok &&
			printed(selector.X) == "ir" &&
			selector.Sel.Name == "SortedMap" &&
			len(typed.Indices) == 2 &&
			generator.sortedMap != nil {
			definition, ok := generator.sortedMap.Type.(*ast.MapType)
			if !ok || printed(definition.Key) != "K" || printed(definition.Value) != "V" {
				return "", errors.New("state copy: ir.SortedMap definition is no longer map[K]V")
			}
			return generator.copyMap(printed(typed), typed.Indices[0], typed.Indices[1], value)
		}
		return "", errors.New("state copy: unsupported field type " + printed(typed))
	case *ast.InterfaceType:
		return "", errors.New("state copy: anonymous interface requires an explicit copier")
	default:
		return "", errors.New("state copy: unsupported field type " + printed(typed))
	}
}

// A fixed array is a value copy only when its element copier preserves the value.
// This does not carry containerFits across units: it stays an ordinary owned map,
// copied in each snapshot. Making it a programFact needs a later, audited change.
// A refused element answers false, so the enclosing array keeps its own refusal message.
func (generator *generator) fixedArrayCopiesByValue(array *ast.ArrayType) bool {
	if array.Len == nil {
		return false
	}
	element, copyError := generator.copy(array.Elt, "item")
	return copyError == nil && element == "item"
}

func (generator *generator) copyField(owner string, id *ast.Ident, field *ast.Field) (string, error) {
	copied, copyError := generator.copy(field.Type, "value."+id.Name)
	if copyError != nil {
		return "", fmt.Errorf("%s: %s.%s: %w", generator.positions.Position(field.Pos()), owner, id.Name, copyError)
	}
	return copied, nil
}
func (generator *generator) copyMap(ty string, key, item ast.Expr, value string) (string, error) {
	keyCopy, keyError := generator.copy(key, "key")
	if keyError != nil {
		return "", keyError
	}
	itemCopy, itemError := generator.copy(item, "item")
	if itemError != nil {
		return "", itemError
	}
	return "func(value " +
		ty +
		") " +
		ty +
		" {if value==nil{return nil}; result:=make(" +
		ty +
		",len(value)); for key,item:=range value {result[" +
		keyCopy +
		"]=" +
		itemCopy +
		"}; return result}(" +
		value +
		")", nil
}

// loadGenerator reads the IR's types and go/compiler/lower's, with lowerInput read in place of the file that declares
// the lowering struct, wherever go/compiler/lower keeps it: the overlay's edited copy of that file, or the file itself.
func loadGenerator(repository, lowerInput string) (*generator, error) {
	generator := &generator{
		irTypes:   map[string]ast.Expr{},
		types:     map[string]ast.Expr{},
		needed:    map[string]bool{"lowering": true},
		positions: token.NewFileSet(),
	}

	irFiles, globError := filepath.Glob(filepath.Join(repository, "go/compiler/ir/*.go"))
	if globError != nil {
		return nil, globError
	}
	irPositions := token.NewFileSet()
	for _, path := range irFiles {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(irPositions, path, nil, 0)
		if parseFileError != nil {
			return nil, parseFileError
		}
		for _, decl := range file.Decls {
			if group, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range group.Specs {
					spec, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					generator.irTypes[spec.Name.Name] = spec.Type
					if spec.Name.Name == "SortedMap" {
						generator.sortedMap = spec
					}
					// An unexported struct is reached only through an unexported field, which this table names.
					structure, isStruct := spec.Type.(*ast.StructType)
					if !isStruct || !spec.Name.IsExported() {
						continue
					}
					for _, field := range structure.Fields.List {
						for _, id := range field.Names {
							if id.IsExported() {
								continue
							}
							key := spec.Name.Name + "." + id.Name
							if _, ok := irPrivateFields[key]; !ok {
								return nil, fmt.Errorf(
									"%s: state copy: unexported IR field %s isn't named in state_copy's irPrivateFields; say how a latent copy treats it",
									irPositions.Position(id.Pos()),
									key,
								)
							}
							generator.privateIrFields = append(generator.privateIrFields, key)
						}
					}
				}
			}
		}
	}
	if checkError := generator.checkIrFields(irPositions, irSpecFields); checkError != nil {
		return nil, checkError
	}
	lower := filepath.Join(repository, "go/compiler/lower")
	loweringFile, loweringFileError := declared.Type(lower, "lowering")
	if loweringFileError != nil {
		return nil, loweringFileError
	}
	paths, globError := filepath.Glob(filepath.Join(lower, "*.go"))
	if globError != nil {
		return nil, globError
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		input := path
		if path == loweringFile {
			input = lowerInput
		}
		file, parseFileError := parser.ParseFile(generator.positions, input, nil, 0)
		if parseFileError != nil {
			return nil, parseFileError
		}
		declaresLowering := false
		for _, decl := range file.Decls {
			declaresLowering = declaresLowering || declared.DeclaresType(decl, "lowering")
			if group, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range group.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok {
						generator.types[spec.Name.Name] = spec.Type
					}
				}
			}
		}
		// An overlay that lost the struct would leave the generator copying a lowering no census binary has.
		if path == loweringFile && !declaresLowering {
			return nil, fmt.Errorf("%s stands for %s, which declares lowering, but declares no lowering", input, path)
		}
	}
	return generator, nil
}
func generate(repository, lowerInput string) ([]byte, error) {
	generator, loadError := loadGenerator(repository, lowerInput)
	if loadError != nil {
		return nil, loadError
	}
	lowering, isLowering := generator.types["lowering"].(*ast.StructType)
	if !isLowering {
		return nil, errors.New("state copy: lowering: expected a struct")
	}
	var body strings.Builder
	done := map[string]bool{}
	for {
		names := []string{}
		for name := range generator.needed {
			if !done[name] {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		if len(names) == 0 {
			break
		}
		for _, name := range names {
			done[name] = true
			structure, isStruct := generator.types[name].(*ast.StructType)
			if !isStruct {
				// Invariant: needed holds lowering, a struct by the check above, and the names copy adds, each only
				// once it has found that name's type to be a struct.
				panic("state copy: " + name + " is needed but isn't a struct")
			}
			fields := structure.Fields.List
			fmt.Fprintf(&body, "func latentCopy_%s(value %s, seen map[any]any) %s {result:=value;", name, name, name)
			for _, field := range fields {
				if len(field.Names) == 0 {
					return nil, errors.New("state copy: " + name + ": embedded field unsupported")
				}
				for _, id := range field.Names {
					var expression string
					if name == "lowering" && loweringFieldPolicies[id.Name] == scopedAstIdentity {
						if printed(field.Type) != "*ast.Node" {
							return nil, errors.New("state copy: scoped AST identity type changed: " + id.Name)
						}
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "impliedTargetQuery" &&
						printed(field.Type) == "func(*ast.Node) *checker.Type" {
						// Production leaves this test query nil. A closure needs an audited copier.
						fmt.Fprint(
							&body,
							"if value.impliedTargetQuery != nil {panic(\"latent state copy: populated impliedTargetQuery is unsupported\")};",
						)
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "namespaceValues" &&
						printed(field.Type) == "map[*ast.Symbol]bool" {
						// The production prepass publishes this read-only program map once.
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "firstLinkOverflowCheck" &&
						printed(field.Type) == "func() string" {
						// Production leaves this test stand-in for RelationOverflow nil, as it does impliedTargetQuery.
						fmt.Fprint(
							&body,
							"if value.firstLinkOverflowCheck != nil {panic(\"latent state copy: populated firstLinkOverflowCheck is unsupported\")};",
						)
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "sourceIdentities" &&
						printed(field.Type) == "map[*ast.Node]ir.SourceIdentity" {
						// Shared on purpose: a cache of identities that are functions of the program alone, one map for
						// every lowering of a latent run (lower.go.txt's latentRun), so a copy reads and fills the same
						// one.
						expression = "value." + id.Name
					} else if name == "lowering" && id.Name == "viewSites" && printed(field.Type) == "*viewSiteIndex" {
						// Shared on purpose: a function of the program alone, every property access and getter of its
						// modules, which view checks against the module order it asks each time and builds again from
						// another (view_sites.go, #q1hyhzc). One holder serves every lowering of a latent run, so a
						// copy walks the index its original built instead of walking the whole program again. The
						// counts and judged accesses beside it, checkedFieldWrites, viewSiteSeen, viewSiteTrue and
						// viewSiteJudged, are deep copies, and roll back with CheckedFields; viewSiteJudged's errors
						// are shared values nothing writes, as unlowerable's is (#715zjph).
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "placeholderSlots" &&
						printed(field.Type) == "*placeholderSlotCache" {
						// Shared on purpose, as viewSites is: notePlaceholderSlots' answer by checker and program, a
						// function of the two alone, which a lowering under a type mapper or a kept slot neither reads
						// nor fills (placeholder.go, #6xt6p1f). A lowering only ever clones its maps out, so a copy
						// sharing the holder can't write into another lowering's answer, and the PlaceholderSources and
						// PlaceholderViews it holds are deep copies with the rest of its IR.
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "viewedElements" &&
						printed(field.Type) == "*viewedElementsCache" {
						// Shared on purpose, as placeholderSlots is: collectViewedElements' answer by checker and
						// program, a function of the two alone for a fresh lowering, which any other neither reads nor
						// fills (viewed_elements_cache.go, #hjspb3b). A lowering only ever takes copies out, so a copy
						// sharing the holder can't write into another lowering's answer, and the fields a hit installs
						// are deep copies with the rest of the lowering.
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "inheritance" &&
						printed(field.Type) == "*inheritanceCache" {
						// Shared on purpose, as viewedElements is: noteInheritance's answer by checker and program, a
						// function of the two and the modules alone (inheritance_cache.go, #hjspb3b). A lowering only
						// ever clones derivedAncestors out, so a copy sharing the holder can't write into another
						// lowering's answer, and the derivedAncestors it holds is a deep copy with the rest of the
						// lowering.
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "accessorNamesHeld" &&
						printed(field.Type) == "*accessorNamesCache" {
						// Shared on purpose, as inheritance is: noteAccessorNames' answer by program, a function of
						// the modules' syntax alone (accessor_names_cache.go, #hjspb3b). A lowering only ever clones
						// accessorNames out, so a copy sharing the holder can't write into another lowering's answer,
						// and the accessorNames it holds is a deep copy with the rest of the lowering.
						expression = "value." + id.Name
					} else if name == "lowering" &&
						id.Name == "expansiveGenericsHeld" &&
						printed(field.Type) == "*expansiveGenericsCache" {
						// Shared on purpose, as inheritance is: expansiveGenerics' stop by checker and program, a
						// function of the two and the modules alone (expansive_generics_cache.go, #bmqm0k1). A lowering
						// holds nothing of the answer, only returns its stop, a *Refused nothing writes, so a copy
						// sharing the holder can't write into another lowering's answer.
						expression = "value." + id.Name
					} else {
						copied, copyError := generator.copyField(name, id, field)
						if copyError != nil {
							return nil, copyError
						}
						expression = copied
					}
					if expression != "value."+id.Name {
						fmt.Fprintf(&body, "result.%s=%s;", id.Name, expression)
					}
				}
			}
			body.WriteString("return result}\n")
			fmt.Fprintf(
				&body,
				"func latentCopyPointer_%s(value *%s, seen map[any]any) *%s {if value==nil{return nil}; if prior,ok:=seen[value];ok{return prior.(*%s)};result:=new(%s);seen[value]=result; *result=latentCopy_%s(*value,seen);return result}\n",
				name,
				name,
				name,
				name,
				name,
				name,
			)
		}
	}
	// Capture/install only the fields explicitly marked as carried program facts.
	// The ordinary typed snapshot above retains these scalars through rollback.
	facts := []string{}
	for _, field := range lowering.Fields.List {
		for _, id := range field.Names {
			if loweringFieldPolicies[id.Name] == programFact {
				if ty := printed(field.Type); ty != "bool" && ty != "map[*ast.Node]bool" && ty != "map[string]bool" {
					return nil, errors.New("state copy: program fact " + id.Name + " needs an audited carry")
				}
				facts = append(facts, id.Name)
			}
		}
	}
	sort.Strings(facts)
	if len(facts) > 0 {
		body.WriteString("type latentProgramFacts struct {")
		for _, name := range facts {
			for _, field := range lowering.Fields.List {
				for _, id := range field.Names {
					if id.Name == name {
						fmt.Fprintf(&body, "%s %s;", name, printed(field.Type))
					}
				}
			}
		}
		body.WriteString(
			"}\nfunc latentCaptureProgramFacts(value *lowering) latentProgramFacts { return latentProgramFacts{",
		)
		for _, field := range facts {
			fmt.Fprintf(&body, "%s:value.%s,", field, field)
		}
		body.WriteString("}}\nfunc (value *lowering) latentApplyProgramFacts(facts latentProgramFacts) {")
		for _, field := range facts {
			fmt.Fprintf(&body, "value.%s=facts.%s;", field, field)
		}
		body.WriteString("}\n")
	}
	// Both copies' answers for unexported IR fields, from irPrivateFields, so the table has one home.
	keys := make([]string, 0, len(irPrivateFields))
	for key := range irPrivateFields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	body.WriteString(
		"// latentPrivateIRField is whether the full copy leaves an unexported IR field at its zero value.\n",
	)
	body.WriteString("func latentPrivateIRField(v reflect.Value, index int) bool {field:=v.Type().Field(index).Name;")
	for _, key := range keys {
		owner, field, _ := strings.Cut(key, ".")
		test := "v.Type()==reflect.TypeFor[ir." + owner + "]()&&field==" + fmt.Sprintf("%q", field)
		switch irPrivateFields[key] {
		case privateNil:
			fmt.Fprintf(
				&body,
				"if %s {if !v.Field(index).IsNil(){panic(%q)}; return true};",
				test,
				"latent state copy: populated IR cache "+key+" is unsupported",
			)
		case privateEmpty:
			fmt.Fprintf(&body, "if %s {return true};", test)
		}
	}
	body.WriteString("return false}\n")
	body.WriteString(
		"// latentSharedIRPointer is whether the full copy shares an IR pointer rather than copying what it points to.\n",
	)
	body.WriteString("func latentSharedIRPointer(t reflect.Type) bool {")
	for _, key := range keys {
		if irPrivateFields[key] == privateShared {
			owner, _, _ := strings.Cut(key, ".")
			fmt.Fprintf(&body, "if t==reflect.TypeFor[*ir.%s]() {return true};", owner)
		}
	}
	body.WriteString("return false}\n")
	generator.specFunctionCopy(&body)
	generator.specMutableFields(&body)
	// Only imports actually mentioned in generated field types are needed.
	var header strings.Builder
	header.WriteString("package lower\nimport(\n\"reflect\"\n")
	for _, pair := range [][2]string{
		{"ast", "github.com/microsoft/TypeScript/tsc/shim/ast"},
		{"checker", "github.com/microsoft/TypeScript/tsc/shim/checker"},
		{"ir", "github.com/system-inc/adamic/go/compiler/ir"},
	} {
		if strings.Contains(body.String(), pair[0]+".") {
			fmt.Fprintf(&header, "%q\n", pair[1])
		}
	}
	header.WriteString(")\n")
	text, formatError := format.Source([]byte(header.String() + body.String()))
	if formatError != nil {
		return nil, formatError
	}
	return text, nil
}
func main() {
	if len(os.Args) != 4 {
		fail(errors.New("usage: state_copy repository overlaid-lowering-struct-file output.go"))
	}
	text, generateError := generate(os.Args[1], os.Args[2])
	if generateError != nil {
		fail(generateError)
	}
	if writeError := os.WriteFile(os.Args[3], text, 0o600); writeError != nil {
		fail(fmt.Errorf("writing %s: %w", os.Args[3], writeError))
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, "state_copy:", sourceError)
	os.Exit(1)
}
