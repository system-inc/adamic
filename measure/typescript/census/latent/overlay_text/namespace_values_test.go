package overlay_text

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLatentNamespaceValueScanEntryMatchesMain(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	// Reads: measure/typescript/census/latent/lower.go.txt
	// Reads: measure/typescript/census/latent/units.go.txt
	// Reads: measure/typescript/census/latent/speculative.go.txt
	repo := filepath.Join("..", "..", "..", "..", "..")
	// Main's side is read from the file that declares each method, wherever compiler/lower keeps it.
	lowerAnchors := []struct{ method, text string }{
		{
			"namespaceInitialization",
			"func (lowering *lowering) namespaceInitialization(modules []*ast.SourceFile) error {\n\tlowering.noteNamespaceValues(modules)\n",
		},
		{"noteNamespaceValues", "func (lowering *lowering) noteNamespaceValues(modules []*ast.SourceFile) {"},
		{"namespaceHasValue", "return lowering.namespaceValues[lowering.symbol(declaration.Name())]"},
	}
	for _, anchor := range lowerAnchors {
		if strings.Count(readMainLowerDeclaring(test, "lowering", anchor.method), anchor.text) != 1 {
			test.Errorf("lowering.%s: namespace value scan hook moved: %q", anchor.method, anchor.text)
		}
	}
	anchors := []struct{ path, text string }{
		{
			"measure/typescript/census/latent/lower.go.txt",
			"l := fresh()\n\t\t\t\tl.latentInstallNamespaceValues(&namespaceFacts)",
		},
		{
			"measure/typescript/census/latent/units.go.txt",
			"base := fresh()\n\t\tbase.latentInstallNamespaceValues(&namespaceFacts)",
		},
		{
			"measure/typescript/census/latent/speculative.go.txt",
			"l.latentInstallNamespaceValues(&namespaceFacts)\n\t\t\tl.latentRegister(program.Files())",
		},
		{
			"measure/typescript/census/latent/lower.go.txt",
			"l.namespaceValues = facts.values\n\tfirst := len(latentFindings)\n\terr := l.latentRefuse(file)",
		},
	}
	for _, anchor := range anchors {
		source, readError := os.ReadFile(filepath.Join(repo, anchor.path))
		if readError != nil {
			test.Fatal(readError)
		}
		if strings.Count(string(source), anchor.text) != 1 {
			test.Errorf("%s: namespace value scan hook moved: %q", anchor.path, anchor.text)
		}
	}
}
