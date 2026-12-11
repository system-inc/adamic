// Package darwin is verify's steps over the darwin build: the pool Mac's leg (go/internal/apple, and the compilers its
// tests build) and every file go builds for darwin alone, which no linux unit of the line ever compiles.
//
//   - DarwinVet (vet.go): go vet of the darwin build over the leg's packages and each darwin-only file's, so a
//     darwin-only file that doesn't compile is the change's red where it lands.
//   - Darwin (record.go): a change touching a darwin path passes on a pool Mac's leg recorded at the change's
//     darwinPaths (darwin_paths.go), read from records the runner lays outside the tree (leg_record.go).
//
// listing.go holds what the darwin steps share: the leg's packages and the tree's darwin-only files. The darwin
// commands a hand writing a record runs (darwin-paths, darwin-a-paths) read ReadPathsDigest and ReadAPaths.
package darwin

// legPattern is the darwin leg's own packages as a go pattern: what the pool Mac's go test runs.
const legPattern = "./go/internal/apple/..."

// legDirectory is the directory legPattern reaches. The compiler map's entries for it and for every package below it
// name the compilers the leg builds.
const legDirectory = "go/internal/apple"
