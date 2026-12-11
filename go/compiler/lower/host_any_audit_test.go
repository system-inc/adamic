package lower

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Host anys are reachable only along admitted member edges. Rule 800 gates a
// direct unregistered access; host-object coverage gates the same hop through a
// view. Library containers carry their arguments, not an exemption for a host
// object inside one. Library-owned any declarations have their separate audit.
func TestHostAnyAudit(test *testing.T) {
	test.Parallel()
	allowed := hostAnyModelled(test)
	audit := newHostAnyAudit(test)
	audit.run(test, allowed)
}

type hostAnyRoot struct {
	symbol      *ast.Symbol
	declaration *ast.Node
}

type hostAnyFinding struct {
	Root  string
	Path  string
	Where string
}

type hostAnyAudit struct {
	program  *load.Program
	checker  *checker.Checker
	members  map[string]bool
	roots    map[string][]hostAnyRoot
	types    map[*checker.Type]bool
	states   int
	findings []hostAnyFinding
}

func newHostAnyAudit(test *testing.T) *hostAnyAudit {
	test.Helper()
	file := filepath.Join(test.TempDir(), "host-any.a")
	// Loading the bundled Node index also loads the declarations of the registered
	// modules. Keep a module namespace to resolve compatibility registrations such
	// as node:process.cwd to the checker's actual Process.cwd declaration.
	source := `import * as auditProcess from 'node:process';
import 'node:fs'; import 'node:perf_hooks'; import 'node:console';
import 'node:buffer'; import 'node:tty'; import 'node:stream';
import 'node:net'; import 'node:path'; import 'node:os';`
	if writeError := os.WriteFile(file, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{file})
	if loadError != nil {
		test.Fatal(loadError)
	}
	typeChecker, release := program.Checker(context.Background(), program.Files()[0])
	test.Cleanup(release)
	audit := &hostAnyAudit{
		program: program,
		checker: typeChecker,
		members: map[string]bool{},
		roots:   map[string][]hostAnyRoot{},
		types:   map[*checker.Type]bool{},
	}
	for name, implemented := range implementedNodeMembers {
		if implemented {
			audit.members[name] = true
		}
	}
	// These two reads are bound by name on process.stdout without registration.
	audit.members["node:tty.WriteStream.isTTY"] = true
	audit.members["node:tty.WriteStream.columns"] = true
	lowering := lowering{program: program, checker: typeChecker}
	seen := map[string]map[*ast.Node]bool{}
	// owners are the host types a registration may name a member by (nodeHostObject), as
	// node:fs.FSWatcher.on names the on FSWatcher inherits.
	owners := map[string]*ast.Node{}
	add := func(name string, symbol *ast.Symbol, declaration *ast.Node) {
		if seen[name] == nil {
			seen[name] = map[*ast.Node]bool{}
		}
		if !seen[name][declaration] {
			seen[name][declaration] = true
			audit.roots[name] = append(audit.roots[name], hostAnyRoot{symbol, declaration})
		}
	}
	for _, file := range program.CompilerProgram().GetSourceFiles() {
		if !load.IsNodeLibrary(file) {
			continue
		}
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if (node.Kind == ast.KindInterfaceDeclaration || node.Kind == ast.KindClassDeclaration) &&
				node.Name() != nil {
				if symbol := lowering.symbol(node.Name()); symbol != nil {
					owners[nodeLibraryName(symbol)] = node.Name()
				}
			}
			if name := node.Name(); name != nil {
				if symbol := lowering.symbol(name); symbol != nil {
					for _, declaration := range symbol.Declarations() {
						// Examine every merged declaration, using the production naming rule.
						// NewSymbol gives the symbol the data SetName and SetDeclarations write into.
						one := ast.NewSymbol()
						one.SetName(symbol.Name())
						one.SetDeclarations([]*ast.Node{declaration})
						member := nodeLibraryName(one)
						if audit.admitted(one) {
							add(member, symbol, declaration)
						}
					}
				}
			}
			node.ForEachChild(visit)
			return false
		}
		file.AsNode().ForEachChild(visit)
	}
	var processType *checker.Type
	var imports ast.Visitor
	imports = func(node *ast.Node) bool {
		if node.Kind == ast.KindNamespaceImport {
			processType = typeChecker.GetTypeAtLocation(node.Name())
		}
		node.ForEachChild(imports)
		return false
	}
	program.Files()[0].AsNode().ForEachChild(imports)
	for name := range audit.members {
		if len(audit.roots[name]) != 0 {
			continue
		}
		if strings.HasPrefix(name, "node:process.") && processType != nil {
			member := strings.TrimPrefix(name, "node:process.")
			if symbol := typeChecker.GetPropertyOfType(processType, member); symbol != nil {
				for _, declaration := range symbol.Declarations() {
					if load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
						add(name, symbol, declaration)
					}
				}
			}
		}
		if dot := strings.LastIndex(name, "."); len(audit.roots[name]) == 0 && dot > 0 && owners[name[:dot]] != nil {
			if symbol := typeChecker.GetPropertyOfType(
				typeChecker.GetTypeAtLocation(owners[name[:dot]]),
				name[dot+1:],
			); symbol != nil {
				for _, declaration := range symbol.Declarations() {
					if load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
						add(name, symbol, declaration)
					}
				}
			}
		}
		if len(audit.roots[name]) == 0 {
			test.Errorf("registered host member has no bundled declaration: %s", name)
		}
	}
	return audit
}

// Modelled positions come only from declaration-wide tables in the audit.
// A Forms column scopes a row to call forms, never its declaration's whole any.
func hostAnyModelled(test *testing.T) map[string]bool {
	test.Helper()
	allowed := map[string]bool{}
	location := regexp.MustCompile(`(?:[A-Za-z0-9_./-]+\.d\.ts):[1-9][0-9]*`)
	for _, row := range hostAnyModelledRows(test) {
		if _, formScoped := row["Forms"]; formScoped {
			continue
		}
		for _, cell := range row {
			for _, one := range location.FindAllString(cell, -1) {
				allowed[one] = true
			}
		}
	}
	return allowed
}

// Read column names rather than prose, so even an empty Forms cell fails closed.
func hostAnyModelledRows(test *testing.T) []map[string]string {
	test.Helper()
	data, readError := os.ReadFile("../../../go/compiler/lower/host_any_audit.md")
	if readError != nil {
		test.Fatal(readError)
	}
	found, active := false, false
	var columns []string
	var rows []map[string]string
	for index, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "## ") {
			active = strings.TrimSpace(line) == "## Modelled"
			found = found || active
			columns = nil
		}
		line = strings.TrimSpace(line)
		if !active || !strings.HasPrefix(line, "|") {
			columns = nil
			continue
		}
		// A cell may hold an escaped pipe, `number \| boolean` in the events.d.ts row, which is text, not
		// a column break, so only unescaped pipes split.
		cells := strings.Split(strings.ReplaceAll(strings.Trim(line, "|"), `\|`, "\x00"), "|")
		for index := range cells {
			cells[index] = strings.TrimSpace(strings.ReplaceAll(cells[index], "\x00", `\|`))
		}
		if strings.Trim(cells[0], "-: ") == "" {
			continue
		}
		if columns == nil {
			columns = cells
			continue
		}
		if len(cells) != len(columns) {
			test.Fatalf("host_any_audit.md:%d: malformed Modelled table row", index+1)
		}
		row := map[string]string{}
		for index, column := range columns {
			row[column] = cells[index]
		}
		rows = append(rows, row)
	}
	if !found {
		test.Fatal("host_any_audit.md has no Modelled section")
	}
	return rows
}

func hostAnyLibraryFile(file *ast.SourceFile) bool {
	if file == nil {
		return false
	}
	name := file.FileName().AsString()
	return load.IsNodeLibrary(file) || strings.HasPrefix(name, "bundled:///node/node_modules/undici-types/")
}

func (audit *hostAnyAudit) run(test *testing.T, allowed map[string]bool) {
	test.Helper()
	names := []string{}
	for name := range audit.roots {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		type state struct {
			walked *checker.Type
			out    bool
		}
		seen := map[state]bool{}
		findingSeen := map[string]bool{}
		var walk func(*checker.Type, bool, *ast.Node, string)
		walk = func(walked *checker.Type, out bool, site *ast.Node, path string) {
			if walked == nil {
				return
			}
			audit.types[walked] = true
			if walked.Flags()&checker.TypeFlagsAny != 0 {
				if !out || site == nil || !hostAnyLibraryFile(ast.GetSourceFileOfNode(site)) {
					return
				}
				file := ast.GetSourceFileOfNode(site).FileName().AsString()
				file = strings.TrimPrefix(file, "bundled:///node/node_modules/@types/node/")
				file = strings.TrimPrefix(file, "bundled:///node/node_modules/")
				location := fmt.Sprintf("%s:%d", file, audit.program.Line(site))
				if !allowed[location] && !findingSeen[location] {
					findingSeen[location] = true
					audit.findings = append(audit.findings, hostAnyFinding{name, path, audit.program.Where(site)})
				}
				return
			}
			if walked.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
				for index, part := range walked.Types() {
					walk(part, out, site, fmt.Sprintf("%s.arm[%d]", path, index))
				}
				return
			}
			if alias := walked.Alias(); alias != nil {
				for index, argument := range alias.TypeArguments() {
					walk(argument, out, site, fmt.Sprintf("%s.alias-argument[%d]", path, index))
				}
			}
			if walked.Flags()&checker.TypeFlagsObject == 0 {
				return
			}
			if walked.ObjectFlags()&checker.ObjectFlagsReference != 0 {
				for index, argument := range audit.checker.GetTypeArguments(walked) {
					walk(argument, out, site, fmt.Sprintf("%s.type-argument[%d]", path, index))
				}
			}
			if checker.IsTupleType(walked) {
				return
			}
			// The library's own declarations are audited separately. Their type
			// arguments were visited above, including host objects held in containers.
			if symbol := walked.Symbol(); symbol != nil {
				host := false
				for _, declaration := range symbol.Declarations() {
					host = host || hostAnyLibraryFile(ast.GetSourceFileOfNode(declaration))
				}
				if !host {
					return
				}
			}
			canonical := walked
			if walked.ObjectFlags()&checker.ObjectFlagsReference != 0 && walked.Target() != nil {
				canonical = walked.Target()
			}
			key := state{canonical, out}
			if seen[key] {
				return
			}
			seen[key] = true
			audit.states++
			for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
				for index, signature := range audit.checker.GetSignaturesOfType(walked, kind) {
					declaration := signature.Declaration()
					if declaration == nil {
						declaration = site
					}
					walk(
						audit.checker.GetReturnTypeOfSignature(signature),
						out,
						declaration,
						fmt.Sprintf("%s.signature[%d:%d].return", path, kind, index),
					)
					for _, parameter := range signature.Parameters() {
						for _, pd := range parameter.Declarations() {
							walk(
								audit.checker.GetTypeOfSymbolAtLocation(parameter, pd),
								!out,
								pd,
								fmt.Sprintf("%s.signature[%d:%d].parameter(%s)", path, kind, index, parameter.Name()),
							)
						}
					}
				}
			}
			properties := slices.Clone(audit.checker.GetPropertiesOfType(walked))
			sort.Slice(properties, func(left, right int) bool {
				return properties[left].Name() < properties[right].Name()
			})
			for _, property := range properties {
				if !audit.admitted(property) {
					continue
				} // Gated by rule 800 and host-object coverage.
				for _, declaration := range property.Declarations() {
					walk(
						audit.checker.GetTypeOfSymbolAtLocation(property, declaration),
						out,
						declaration,
						path+"."+property.Name(),
					)
				}
			}
		}
		for _, root := range audit.roots[name] {
			walk(audit.checker.GetTypeOfSymbolAtLocation(root.symbol, root.declaration), true, root.declaration, name)
		}
	}
	for _, finding := range audit.findings {
		test.Errorf("%s: value-carrying any at %s (%s)", finding.Root, finding.Path, finding.Where)
	}
	test.Logf(
		"audited %d registered/bound names; %d types; %d type/polarity states; %d reachable host anys",
		len(names),
		len(audit.types),
		audit.states,
		len(audit.findings),
	)
}

// Bound stdout reads remain audit roots; registered hops use the production
// declaration check, including namespace-scoped structural members.
func (audit *hostAnyAudit) admitted(symbol *ast.Symbol) bool {
	name := nodeLibraryName(symbol)
	return audit.members[name] && (!implementedNodeMembers[name] || nodeLibraryMemberImplemented(symbol))
}
