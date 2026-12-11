package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/catalog"
)

// The toolchain explain names is the one the go command selects from go.mod: its toolchain line over its go line.
func TestToolchainsOf(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name     string
		goModule string
		want     map[string]string
	}{
		{
			name:     "a toolchain line wins over the go line",
			goModule: "module example.com/project\n\ngo 1.27\n\ntoolchain go1.27.1\n\nrequire example.com/other v1.0.0\n",
			want:     map[string]string{"go": "1.27.1"},
		},
		{
			name:     "the go line alone",
			goModule: "module example.com/project\n\ngo 1.27.2\n",
			want:     map[string]string{"go": "1.27.2"},
		},
		{
			name:     "neither line",
			goModule: "module example.com/project\n",
		},
	} {
		toolchains, toolchainsError := toolchainsOf([]byte(example.goModule))
		if example.want == nil {
			if toolchainsError == nil {
				test.Errorf("%s: toolchainsOf = %v, want an error", example.name, toolchains)
			}
			continue
		}
		if toolchainsError != nil {
			test.Errorf("%s: %v", example.name, toolchainsError)
			continue
		}
		if !maps.Equal(toolchains, example.want) {
			test.Errorf("%s: toolchainsOf = %v, want %v", example.name, toolchains, example.want)
		}
	}
}

// Verify holds CatalogApply in its Test phase, which the library runs after every Preflight, Build and Check step
// wherever the list names it, so a change whose plan is red never gets as far as applying the catalog's patches.
func TestVerifyHoldsCatalogApplyInTest(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{"go.mod": "module example.com/project\n\ngo 1.27\n"})
	project, projectError := projectAt(root)
	if projectError != nil {
		test.Fatal(projectError)
	}
	index := slices.IndexFunc(project.Verify.Steps, func(step steward.Step) bool {
		return step.Name == catalog.ApplyName
	})
	if index < 0 || project.Verify.Steps[index].Phase != report.PhaseTest {
		test.Errorf("verify holds %s at %d of %d steps, want it in the Test phase", catalog.ApplyName, index,
			len(project.Verify.Steps))
	}
}
