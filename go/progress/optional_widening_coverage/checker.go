// Query the actual pinned Adamic checker without lowering or producing executable code.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	bridge "github.com/system-inc/adamic/go/compiler/bridge/typescript_go/checker"
	"os"
	"path/filepath"
)

type site struct {
	File                       string
	Line, Column               int
	Kind, Text, Source, Target string
}

// siteRow is what the checker says of one site. Its fields are in the order of their JSON names, so a row encodes
// with its keys sorted, as the map it replaces did.
type siteRow struct {
	CensusSource string       `json:"census_source"`
	CensusTarget string       `json:"census_target"`
	Diagnostics  int          `json:"diagnostics"`
	Flags        uint32       `json:"flags"`
	Id           string       `json:"id"`
	Members      []memberRow  `json:"members"`
	Never        bool         `json:"never"`
	Relation     *relationRow `json:"relation"`
	Type         string       `json:"type"`
}

// memberRow is one member of a site's union type, its fields in the order of their JSON names.
type memberRow struct {
	Flags uint32 `json:"flags"`
	HasId bool   `json:"has_id"`
	Never bool   `json:"never"`
	Type  string `json:"type"`
}

func main() {
	if runError := run(os.Args); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "checker: "+runError.Error())
		os.Exit(1)
	}
}

// run answers for the sites listed at arguments[2] against the program configured at arguments[1], writing the
// rows to arguments[3]. arguments is the command line as os.Args holds it, its program name first.
func run(arguments []string) error {
	if len(arguments) != 4 && len(arguments) != 5 {
		return fmt.Errorf("usage: checker CONFIG SITES OUTPUT [--diagnostics]")
	}
	var sites []site
	data, readError := os.ReadFile(arguments[2])
	if readError != nil {
		return fmt.Errorf("reading the sites: %w", readError)
	}
	if decodeError := json.Unmarshal(data, &sites); decodeError != nil {
		return fmt.Errorf("decoding the sites: %w", decodeError)
	}
	program, openError := bridge.Open(arguments[1], nil)
	if openError != nil {
		return fmt.Errorf("opening %s: %w", arguments[1], openError)
	}
	diagnostics := -1
	if len(arguments) == 5 {
		if arguments[4] != "--diagnostics" {
			return fmt.Errorf("unknown option %s", arguments[4])
		}
		backgroundContext := context.Background()
		diagnostics = len(program.Compiler.GetSyntacticDiagnostics(backgroundContext, nil)) +
			len(program.Compiler.GetConfigFileParsingDiagnostics()) +
			len(program.Compiler.GetProgramDiagnostics()) +
			len(program.Compiler.GetGlobalDiagnostics(backgroundContext)) +
			len(program.Compiler.GetBindDiagnostics(backgroundContext, nil)) +
			len(program.Compiler.GetSemanticDiagnostics(backgroundContext, nil))
	}
	var rows []siteRow
	for _, site := range sites {
		filename := filepath.Join(filepath.Dir(arguments[1]), "src/compiler", site.File)
		file := program.Compiler.GetSourceFile(tspath.RootedFilePath(filename))
		if file == nil {
			return fmt.Errorf("%s is not in the program", filename)
		}
		lines := scanner.GetECMALineStarts(file)
		position := int(lines[site.Line-1]) + site.Column - 1
		var found *ast.Node
		var visit func(*ast.Node) bool
		visit = func(node *ast.Node) bool {
			start := scanner.GetTokenPosOfNode(node, file, false)
			if start == position && fmt.Sprint(node.Kind) == site.Kind && file.Text()[start:node.End()] == site.Text {
				found = node
			}
			node.ForEachChild(visit)
			return false
		}
		visit(file.AsNode())
		if found == nil {
			return fmt.Errorf("unbound %s:%d:%d", site.File, site.Line, site.Column)
		}
		typeChecker, release := program.Compiler.GetTypeCheckerForFile(context.Background(), file)
		subjectType := typeChecker.GetTypeAtLocation(found)
		var parts []memberRow
		if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
			for _, member := range subjectType.Types() {
				parts = append(parts, memberRow{
					Type:  typeChecker.TypeToString(member),
					Flags: uint32(member.Flags()),
					Never: member.Flags()&checker.TypeFlagsNever != 0,
					HasId: typeChecker.GetPropertyOfType(member, "id") != nil,
				})
			}
		}
		rows = append(rows, siteRow{
			Id:           fmt.Sprintf("%s:%d:%d", site.File, site.Line, site.Column),
			Type:         typeChecker.TypeToString(subjectType),
			Flags:        uint32(subjectType.Flags()),
			Never:        subjectType.Flags()&checker.TypeFlagsNever != 0,
			Relation:     valueTrace(typeChecker, found, targetAt(typeChecker, found), "root"),
			Members:      parts,
			Diagnostics:  diagnostics,
			CensusSource: site.Source,
			CensusTarget: site.Target,
		})
		release()
	}
	out, createError := os.Create(arguments[3])
	if createError != nil {
		return fmt.Errorf("creating %s: %w", arguments[3], createError)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if encodeError := encoder.Encode(rows); encodeError != nil {
		// Ignored: the failed encode is returned, which is the outcome, and the half-written file is never read.
		out.Close()
		return fmt.Errorf("writing %s: %w", arguments[3], encodeError)
	}
	if closeError := out.Close(); closeError != nil {
		return fmt.Errorf("closing %s: %w", arguments[3], closeError)
	}
	return nil
}
