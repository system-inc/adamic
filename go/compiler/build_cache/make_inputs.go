package build_cache

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
)

// Inputs are everything that can change a product. Name is one per build function. Files are repository-relative files
// and directories, valued by content (a file by its git blob id and exec bit, a directory by every name and file under
// it, sorted). Flags are every flag and environment value the build reads. Toolchain names the tools, from Tool or
// runtime.Version(). Modules, when set, are the Go modules a go request's build reaches, valued by their entries on the
// tree at hand in place of go.mod and go.sum whole (#xywf356); nil keys those as Files, as every product did. Unreached
// names each of keyedSettings that can't reach the build, with what proves it: the product's keys leave that setting
// out, so a run that sets it finds the product a run without it built. Only the native runtime's archives are heard to
// say so (archiveName), and only a recipe TestOnlyTheRuntimeArchivesSayASettingCantReachThem lists may.
type Inputs struct {
	Name      string
	Files     []string
	Flags     []string
	Toolchain []string
	Modules   *ModuleInputs
	Unreached map[string]string `json:",omitempty"`
}

// ModuleInputs are the modules a build reaches: the graph, the tree's root go.work when Work, else the module at
// Module, a directory relative to the root (`GOWORK=off`), and either Closure, the modules a go request's go list -deps
// names, main ones included, valued by module_graph.Value with its refusals, or Declared, the paths of the non-main
// modules a build declares it reaches (DeclaredModules), valued by module_graph.Declared.
type ModuleInputs struct {
	Work     bool
	Module   string
	Closure  []module_graph.Module
	Declared []string
}

// DeclaredModules are the modules at modulePaths, non-main ones of the tree's workspace, as a product's Inputs declare
// what its build reaches: compiler_inputs' module lists beside its file sets, for a product that runs a compiler its
// test binary already links. A key holds each by its entry on the tree at hand, in place of go.mod and go.sum whole
// (#xywf356).
func DeclaredModules(modulePaths []string) *ModuleInputs {
	return &ModuleInputs{Work: true, Declared: slices.Clone(modulePaths)}
}
