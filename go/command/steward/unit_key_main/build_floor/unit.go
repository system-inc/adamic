package build_floor

// A Checkout is the tree the floor reads: where it is, its tracked paths and each path's value in its index.
type Checkout struct {
	// Root is the checkout's directory.
	Root string
	// Tracked is every tracked path, sorted.
	Tracked []string
	// Value is a tracked path's value as the index holds it, so two files with one value are one content.
	Value func(relative string) (string, error)
}

// A Unit is what the floor judges: a test unit as its key holds it. The paths are from the checkout's root.
type Unit struct {
	// Package is the unit's import path and Directory its package directory.
	Package   string
	Directory string
	// Module is the import path of the checkout's root module.
	Module string
	// Closure is the files its test binary compiles, the ones that sit in the checkout, and the files they embed.
	Closure []string
	// Unrun are the Go files of Closure no package of the closure compiles: one a package embeds, bytes in the binary,
	// and a test file of a dependency's own directory, which the go command reads and no consumer compiles. The key
	// reads them, and the walker doesn't read their sites.
	Unrun []string
	// Reads is every other file its key reads by content: its declared reads, its declared compilers' closures, and the
	// files beside the packages of its closure.
	Reads []string
	// Gitlinks are the submodules its key holds whole, at their commits.
	Gitlinks []string
	// Compilers are the import paths of the compilers its key declares.
	Compilers []string
	// Packages are the import paths of the packages its closure and its declared compilers' closures hold, a test
	// variant by its package's own path: what a ruled site's listed packages are checked against.
	Packages []string
}
