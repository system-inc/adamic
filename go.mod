module github.com/system-inc/adamic

go 1.27

toolchain go1.27.1

// Stage 0 reads the checker's proven types in process, through the shims cohere generates over
// typescript-go's internals. They live in the cohere submodule: one checker for both, pinned
// to cohere's TypeScript submodule commit (see go/compiler/load/pin_test.go), with nothing copied.
replace (
	github.com/microsoft/TypeScript/tsc => ./libraries/cohere/libraries/typescript_go/tsc
	github.com/system-inc/cohere => ./libraries/cohere
	github.com/microsoft/TypeScript/tsc/shim/format => ./libraries/cohere/libraries/typescript_shim/format
	github.com/microsoft/TypeScript/tsc/shim/incremental => ./libraries/cohere/libraries/typescript_shim/incremental
	github.com/system-inc/cohere/modules/static_single_assignment => ./libraries/cohere/modules/static_single_assignment
	github.com/system-inc/cohere/modules/mutation_aliasing => ./libraries/cohere/modules/mutation_aliasing
	github.com/system-inc/cohere/modules/go_cache => ./libraries/cohere/modules/go_cache
	github.com/system-inc/cohere/modules/go_listing => ./libraries/cohere/modules/go_listing
	github.com/system-inc/cohere/modules/jsonc => ./libraries/cohere/modules/jsonc
	github.com/system-inc/cohere/modules/memory_limit => ./libraries/cohere/modules/memory_limit
	github.com/system-inc/cohere/modules/unicode_properties => ./libraries/cohere/modules/unicode_properties
	github.com/microsoft/TypeScript/tsc/shim/ast => ./libraries/cohere/libraries/typescript_shim/ast
	github.com/microsoft/TypeScript/tsc/shim/bundled => ./libraries/cohere/libraries/typescript_shim/bundled
	github.com/microsoft/TypeScript/tsc/shim/checker => ./libraries/cohere/libraries/typescript_shim/checker
	github.com/microsoft/TypeScript/tsc/shim/compiler => ./libraries/cohere/libraries/typescript_shim/compiler
	github.com/microsoft/TypeScript/tsc/shim/core => ./libraries/cohere/libraries/typescript_shim/core
	github.com/microsoft/TypeScript/tsc/shim/locale => ./libraries/cohere/libraries/typescript_shim/locale
	github.com/microsoft/TypeScript/tsc/shim/parser => ./libraries/cohere/libraries/typescript_shim/parser
	github.com/microsoft/TypeScript/tsc/shim/scanner => ./libraries/cohere/libraries/typescript_shim/scanner
	github.com/microsoft/TypeScript/tsc/shim/tsoptions => ./libraries/cohere/libraries/typescript_shim/tsoptions
	github.com/microsoft/TypeScript/tsc/shim/tspath => ./libraries/cohere/libraries/typescript_shim/tspath
	github.com/microsoft/TypeScript/tsc/shim/vfs => ./libraries/cohere/libraries/typescript_shim/vfs
	github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs => ./libraries/cohere/libraries/typescript_shim/vfs/cachedvfs
	github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs => ./libraries/cohere/libraries/typescript_shim/vfs/osvfs
)

require (
	// steward's copy-paths reads Loom's integrate facts file, JSON with comments, through cohere's one reader of
	// such files (go/command/steward/copy_paths.go).
	github.com/system-inc/cohere/modules/jsonc v0.0.0
	github.com/system-inc/cohere/modules/static_single_assignment v0.0.0
	github.com/system-inc/cohere/modules/unicode_properties v0.0.0
	github.com/system-inc/cohere v0.0.0
	github.com/system-inc/steward-go v0.17.0
	github.com/microsoft/TypeScript/tsc/shim/ast v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/bundled v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/checker v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/compiler v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/core v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/locale v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/parser v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/scanner v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/tsoptions v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/tspath v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/vfs v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs v0.0.0
	github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs v0.0.0

	// adamic_lint's rules are go/analysis analyzers run by go vet (go/command/adamic_lint). The version is the one the
	// cohere submodule already requires, so the build graph gains no module.
	golang.org/x/tools v0.53.0
)

// The steward is adamic's own, launched from the root as `go tool steward <command>` by a person and by Loom's
// integrate door alike (go/command/steward).
tool github.com/system-inc/adamic/go/command/steward
