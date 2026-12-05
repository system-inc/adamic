// Package go_plan runs a go product's build by a plan made before the build's window opens (build_cache's goProduct):
// the go command resolved, its arguments, directory and environment, the overlay's map, each outside header's bytes and
// each mutated file's text. Run, inside the window, writes only what the plan holds and runs go. The package holds no
// init and no package variable, so a lean build's census of Run (build_cache's
// TestAGoProductsBuildReadsNoStateButItsInitializers) reads its whole reach here, and a variable added later is a
// finding (#earlycut lever 3, Node's ruling (B) on b20037f75b).
package go_plan

// A Command is the go a plan runs: Program, in Directory with Environment, as Arguments (no -overlay among them), -o
// Output inside the product, then Packages. Verb and Package are the request's, for the build's error.
type Command struct {
	Program, Directory, Output, Verb, Package string
	Arguments, Packages, Environment          []string
}

// A Header is one the build lays into a package: Target, the path in the package it replaces, and Content, its bytes.
type Header struct {
	Target  string
	Content []byte
}

// A Mutation is one mutated file: File, its path in the repository, and Text, every mutation of it applied. Original is
// the file's absolute path, and Pointers the overlay's entries whose replacement is it: Run points each at the copy, or
// replaces Original by the copy when none is.
type Mutation struct {
	File, Text, Original string
	Pointers             []string
}

// New is the plan that runs command over the request's overlay map replace, with headers laid into their packages and
// mutated files laid over what they mutate.
func New(command Command, replace map[string]string, headers []Header, mutated []Mutation) Plan {
	return Plan{command: command, replace: replace, headers: headers, mutated: mutated}
}

// Failed is the plan that couldn't be made, for why: its build fails with it.
func Failed(why string) Plan {
	return Plan{failed: why}
}
