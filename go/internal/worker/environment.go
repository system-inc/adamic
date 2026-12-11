package worker

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func environmentRefusal(field, reason string) error {
	return fmt.Errorf(
		"worker: refused environment field %q: %s; found an unsupported environment contract\n  fix: use a program-declared interface with required readonly string properties",
		field,
		reason,
	)
}

// Ordered string names are bridge metadata. The proven type stays within the
// borrowed checker lifetime, through the environment boundary check; neither
// checker facts nor an environment host object escape into the IR.
func workerEnvironmentFields(types *checker.Checker, proven *checker.Type) ([]string, error) {
	if proven.Flags()&checker.TypeFlagsObject == 0 || proven.Symbol() == nil {
		return nil, environmentRefusal("environment", "type must be a program-declared interface")
	}
	if alias := proven.Alias(); alias != nil {
		for _, declaration := range alias.Symbol().Declarations() {
			if len(declaration.TypeParameters()) != 0 {
				return nil, environmentRefusal("environment", "generic interfaces are not supported")
			}
		}
	}
	symbol := proven.Symbol()
	if len(symbol.Declarations()) == 0 {
		return nil, environmentRefusal("environment", "type must be a program-declared interface")
	}
	for _, declaration := range symbol.Declarations() {
		file := ast.GetSourceFileOfNode(declaration)
		if declaration.Kind != ast.KindInterfaceDeclaration ||
			load.IsLibrary(file) ||
			load.IsPrelude(file) ||
			load.IsNodeLibrary(file) {
			return nil, environmentRefusal("environment", "type must be a program-declared interface")
		}
		if len(declaration.TypeParameters()) != 0 {
			return nil, environmentRefusal("environment", "generic interfaces are not supported")
		}
	}
	if len(types.GetIndexInfosOfType(proven)) != 0 {
		return nil, environmentRefusal("[index]", "index signatures are not supported")
	}
	if len(types.GetSignaturesOfType(proven, checker.SignatureKindCall)) != 0 ||
		len(types.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return nil, environmentRefusal("[call]", "call and construct signatures are not supported")
	}
	fields := make([]string, 0)
	for _, field := range types.GetPropertiesOfType(proven) {
		for _, declaration := range field.Declarations() {
			if declaration.Kind != ast.KindPropertySignature {
				return nil, environmentRefusal(field.Name(), "must be a data property, not a method or accessor")
			}
			if declaration.Name() == nil || (declaration.Name().Kind != ast.KindIdentifier &&
				declaration.Name().Kind != ast.KindStringLiteral &&
				declaration.Name().Kind != ast.KindNumericLiteral) {
				return nil, environmentRefusal(field.Name(), "must have a literal string field name")
			}
		}
		if field.Flags()&ast.SymbolFlagsOptional != 0 {
			return nil, environmentRefusal(field.Name(), "must be required, not optional")
		}
		if !types.IsReadonlySymbol(field) {
			return nil, environmentRefusal(field.Name(), "must be readonly")
		}
		// Runtime ingress is deliberately closed until the bridge validates KV.
		if load.WorkerKv(types, types.GetTypeOfSymbol(field)) {
			return nil, &lower.NotYet{Where: "worker", What: "environment field " +
				strconv.Quote(field.Name()) +
				": a Workers binding in the environment waits on the bridge's KV check"}
		}
		if types.GetTypeOfSymbol(field) != types.GetStringType() {
			return nil, environmentRefusal(field.Name(), "must have type exactly string")
		}
		fields = append(fields, field.Name())
	}
	return fields, nil
}

// Only this path receives an environment. The one-parameter bridges retain their
// exact head-1 bytes. Validate before calling user code, logging names only.
func environmentBridge(handlerImport string, fields []string, async bool) (string, error) {
	bridge := Bridge(handlerImport)
	quoted := make([]string, len(fields))
	for index, name := range fields {
		quoted[index] = strconv.Quote(name)
	}
	declarations := "const environmentFields = [" + strings.Join(quoted, ", ") + "];\n\nexport default {"
	validation := `        const environment = {};
        for (const name of environmentFields) {
            const value = env?.[name];
            if (typeof value !== 'string') {
                console.error('environment binding ' + JSON.stringify(name) + ' is missing or not a string');
                return new Response('internal error', { status: 500 });
            }
            Object.defineProperty(environment, name, { value, enumerable: true });
        }
` + "\t\tlet output;"
	call := "handle(input, environment)"
	if async {
		call = "await " + call
	}
	for _, replacement := range []struct{ needle, value string }{
		{"export default {", declarations},
		{"\t\tlet output;", validation},
		{"output = handle(input);", "output = " + call + ";"},
	} {
		if strings.Count(bridge, replacement.needle) != 1 {
			return "", fmt.Errorf(
				"worker: refused environment bridge: expected exactly one %q; fix: restore the generated bridge template",
				replacement.needle,
			)
		}
		bridge = strings.Replace(bridge, replacement.needle, replacement.value, 1)
	}
	return bridge, nil
}
