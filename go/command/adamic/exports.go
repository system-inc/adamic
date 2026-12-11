package main

import (
	"context"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"os"
	"sort"
)

func crossingType(
	typeChecker *checker.Checker,
	subjectType *checker.Type,
	path string,
	depth int,
) (native.AbiType, error) {
	fail := func(reason string) (native.AbiType, error) {
		return native.AbiType{}, fmt.Errorf("%s: %s", path, reason)
	}
	switch subjectType.Flags() {
	case checker.TypeFlagsNumber:
		return native.AbiType{Kind: "number"}, nil
	case checker.TypeFlagsString:
		return native.AbiType{Kind: "string"}, nil
	}
	// boolean is represented by the checker as the union of true and false.
	if subjectType.Flags()&checker.TypeFlagsBoolean != 0 || (subjectType.Flags()&checker.TypeFlagsUnion != 0 &&
		len(subjectType.Types()) == 2 &&
		subjectType.Types()[0].Flags()&checker.TypeFlagsBooleanLiteral != 0 &&
		subjectType.Types()[1].Flags()&checker.TypeFlagsBooleanLiteral != 0) {
		return native.AbiType{Kind: "boolean"}, nil
	}
	if typeChecker.IsArrayType(subjectType) {
		symbol := subjectType.Symbol()
		if symbol == nil || symbol.Name() != "ReadonlyArray" {
			return fail("ABI requires a readonly array")
		}
		typeArguments := typeChecker.GetTypeArguments(subjectType)
		if len(typeArguments) != 1 {
			return fail("ABI array must have one element type")
		}
		element, crossingTypeError := crossingType(typeChecker, typeArguments[0], path+"[]", depth)
		if crossingTypeError != nil {
			return native.AbiType{}, crossingTypeError
		}
		if element.Kind != "number" && element.Kind != "string" {
			return fail("ABI arrays contain only number or string")
		}
		return native.AbiType{Kind: element.Kind + "[]"}, nil
	}
	if subjectType.Flags()&checker.TypeFlagsObject == 0 {
		return fail("type is outside ABI version 1 crossing set")
	}
	if depth >= 2 {
		return fail("record nesting exceeds depth 2")
	}
	symbol := subjectType.Symbol()
	if symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if declaration.Kind == ast.KindClassDeclaration {
				return fail("class instances are outside ABI version 1")
			}
		}
	}
	if len(typeChecker.GetSignaturesOfType(subjectType, checker.SignatureKindCall)) != 0 ||
		len(typeChecker.GetSignaturesOfType(subjectType, checker.SignatureKindConstruct)) != 0 {
		return fail("callable objects are outside ABI version 1")
	}
	if len(typeChecker.GetIndexInfosOfType(subjectType)) != 0 {
		return fail("index signatures are outside ABI version 1")
	}
	result := native.AbiType{Kind: "record", Fields: []native.AbiField{}}
	for _, field := range typeChecker.GetPropertiesOfType(subjectType) {
		fieldPath := path + "." + field.Name()
		if field.Flags()&ast.SymbolFlagsOptional != 0 {
			return native.AbiType{}, fmt.Errorf("%s: optional fields are outside ABI version 1", fieldPath)
		}
		if !typeChecker.IsReadonlySymbol(field) {
			return native.AbiType{}, fmt.Errorf("%s: ABI requires readonly fields", fieldPath)
		}
		for _, declaration := range field.Declarations() {
			if declaration.Kind != ast.KindPropertySignature {
				return native.AbiType{}, fmt.Errorf("%s: ABI requires record data fields", fieldPath)
			}
		}
		ft, crossingTypeError := crossingType(typeChecker, typeChecker.GetTypeOfSymbol(field), fieldPath, depth+1)
		if crossingTypeError != nil {
			return native.AbiType{}, crossingTypeError
		}
		result.Fields = append(result.Fields, native.AbiField{Name: field.Name(), Type: ft})
	}
	if len(result.Fields) == 0 {
		return fail("an empty object type accepts any non-nullish value, so it is not a record")
	}
	return result, nil
}

func exportSignatures(program *load.Program, names []string) ([]native.AbiExport, error) {
	return exportSignaturesWith(program, names, false)
}

// Workers may select private entry declarations without changing the public build `ABI`.
func exportSignaturesWith(program *load.Program, names []string, entryFunctions bool) ([]native.AbiExport, error) {
	entry := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), entry)
	defer release()
	wanted := map[string]bool{}
	for _, name := range names {
		wanted[name] = true
	}
	exports := []native.AbiExport{}
	module := typeChecker.GetSymbolAtLocation(entry.AsNode())
	if module == nil {
		if len(names) > 0 {
			return nil, fmt.Errorf("entry module has no exports")
		}
		return exports, nil
	}
	symbols := typeChecker.GetExportsOfModule(module)
	if entryFunctions {
		symbols = nil
		for _, statement := range entry.Statements.Nodes {
			if statement.Kind == ast.KindFunctionDeclaration && statement.Name() != nil {
				symbols = append(symbols, typeChecker.GetSymbolAtLocation(statement.Name()))
			}
		}
	}
	for _, symbol := range symbols {
		named := wanted[symbol.Name()]
		if len(names) > 0 && !named {
			continue
		}
		if named {
			delete(wanted, symbol.Name())
		}
		if symbol.Flags()&ast.SymbolFlagsAlias != 0 ||
			len(symbol.Declarations()) != 1 ||
			symbol.Declarations()[0].Kind != ast.KindFunctionDeclaration {
			if named {
				return nil, fmt.Errorf(
					"%s: ABI export must be an entry module export function declaration",
					symbol.Name(),
				)
			}
			continue
		}
		declaration := symbol.Declarations()[0]
		if ast.GetSourceFileOfNode(declaration) != entry {
			if named {
				return nil, fmt.Errorf("%s: ABI export must belong to entry module", symbol.Name())
			}
			continue
		}
		export := native.AbiExport{Name: symbol.Name(), Parameters: []native.AbiField{}}
		var invalid error
		if len(declaration.TypeParameters()) > 0 {
			invalid = fmt.Errorf("%s: generic signatures are outside ABI version 1", symbol.Name())
		}
		for _, parameter := range declaration.Parameters() {
			pd := parameter.AsParameterDeclaration()
			if !ast.IsIdentifier(parameter.Name()) ||
				pd.QuestionToken != nil ||
				pd.Initializer != nil ||
				pd.DotDotDotToken != nil {
				invalid = fmt.Errorf("%s: ABI requires required named parameters", symbol.Name())
				break
			}
			abiType, crossingTypeError := crossingType(
				typeChecker,
				typeChecker.GetTypeAtLocation(parameter),
				symbol.Name()+"."+parameter.Name().Text(),
				0,
			)
			if crossingTypeError != nil {
				invalid = crossingTypeError
				break
			}
			export.Parameters = append(export.Parameters, native.AbiField{Name: parameter.Name().Text(), Type: abiType})
		}
		ret := typeChecker.GetReturnTypeOfSignature(typeChecker.GetSignatureFromDeclaration(declaration))
		if ret.Flags() == checker.TypeFlagsVoid {
			export.Returns = native.AbiType{Kind: "void"}
		} else {
			var crossingTypeError error
			export.Returns, crossingTypeError = crossingType(typeChecker, ret, symbol.Name()+".return", 0)
			if crossingTypeError != nil {
				invalid = crossingTypeError
			}
		}
		if invalid != nil {
			if named {
				return nil, invalid
			}
			continue
		}
		exports = append(exports, export)
	}
	for name := range wanted {
		return nil, fmt.Errorf("%s: no such entry module export", name)
	}
	sort.Slice(exports, func(left, right int) bool { return exports[left].Name < exports[right].Name })
	return exports, nil
}

func compileExportsWith(
	path string,
	names []string,
	entryFunctions bool,
	format lower.ModuleFormat,
) (*ir.Program, []native.AbiExport, int) {
	checked, code := check([]string{path})
	if checked == nil {
		return nil, nil, code
	}
	exports, exportSignaturesWithError := exportSignaturesWith(checked, names, entryFunctions)
	if exportSignaturesWithError != nil {
		// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: "+exportSignaturesWithError.Error())
		return nil, nil, 1
	}
	program, lowerWithOptionsError := lower.LowerWithOptions(
		context.Background(),
		checked,
		loweringOptions(false, format),
	)
	if lowerWithOptionsError != nil {
		// Ignored: the exit code below already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic: "+relative(lowerWithOptionsError.Error()))
		return nil, nil, compilerErrorExit(lowerWithOptionsError)
	}
	for exportIndex := range exports {
		found := -1
		for functionIndex, function := range program.Functions {
			if function.Name == exports[exportIndex].Name && !function.Closure {
				if found >= 0 {
					// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
					fmt.Fprintln(os.Stderr, "adamic: ambiguous ABI function name "+function.Name)
					return nil, nil, 1
				}
				found = functionIndex
			}
		}
		if found < 0 {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: export was not lowered: "+exports[exportIndex].Name)
			return nil, nil, 1
		}
		exports[exportIndex].Function = found
	}
	return program, exports, 0
}
