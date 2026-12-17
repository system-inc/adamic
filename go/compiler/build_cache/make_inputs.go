package build_cache

import "github.com/system-inc/adamic/go/compiler/build_cache/module_graph"

// Inputs are everything that can change a product. Name is one per build function. Files are repository-relative
// files and directories, valued by content (a file by its git blob id and exec bit, a directory by every name and file
// under it, sorted). Flags are every flag and environment value the build reads. Toolchain names the tools, from Tool
// or runtime.Version(). Modules, when set, are the Go modules a go request's build reaches, valued by their entries on
// the tree at hand in place of go.mod and go.sum whole (#xywf356); nil keys those as Files, as every product did.
type Inputs struct {
	Name      string
	Files     []string
	Flags     []string
	Toolchain []string
	Modules   *ModuleInputs
}

// ModuleInputs are the modules a go request's build reaches, as module_graph.Value takes them: the graph, the tree's
// root go.work when Work, else the module at Module, a directory relative to the root (`GOWORK=off`), and Closure, the
// modules its go list -deps names, main ones included.
type ModuleInputs struct {
	Work    bool
	Module  string
	Closure []module_graph.Module
}
