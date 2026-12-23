// Package unit_key is the key of a test unit on the pull-request road: a hash of everything that decides whether a
// package's tests pass, so a merge reruns only the packages whose key has no recorded pass.
//
// It is the wide key of Loom's line (adamic-loom's planner/unitkey.go, keyfor.go, closure.go and unitreads.go), ported
// as the line ran it and valued differently. A unit's key holds:
//
//   - the package, and which of its tests the unit runs;
//   - its closure: every source file the test binary compiles, the files its tests embed and the files its build
//     constraints leave out, each valued by the git index entry of the file (its mode and blob id), or a hash of its
//     bytes where the index holds none, and the Go modules the packages come from, those of the unit's closure and of
//     each compiler's, by an entry for each valued from the go.mod, go.sum and go.work.sum lines that name it and the
//     version go selects of it, or, where those can't stand for what go builds with, by the module files whole;
//   - its reads: the files its tests read outside that closure, which are the package's own files, each file a reads
//     line of executors.txt names for it, and the closure files of each compiler the compiler map declares for it and
//     of each package whose product tests its settle waits on by the product order, each valued the same way, and each
//     submodule it reads at its commit;
//   - its folders: the names directly in the folder of each package of its closure and of each compiler's, a file with
//     git's mode for it and a subfolder by its name alone, so a package added beneath one moves the key and a file
//     added further down doesn't;
//   - the tools, the closed set of switches the gate sets, the gate's own inputs and what a launcher may run, which the
//     caller names and the key holds as given;
//   - the floor: see Floor.
//
// A recorded pass under a key says the same inputs passed before, never that the tests are deterministic: a key whose
// verdict has flipped is one a merge no longer reuses. A run that takes no pass, a fill of main or a cold Integrate, is
// what finds one: the package that failed under a key holding a pass is a finding naming the key, whether its tests
// read an input the key misses or one of them is a flake (whole_suite's second_run.go), and Loom's server, which holds
// the records, drops the pass and lays none under that key again. Only a key that moves is reused after.
//
// Unknown is never a value: a file the key can't read, a tree that isn't its index, a switch it doesn't know, a package
// go can't load, all refuse the key and the unit runs.
package unit_key

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// Scheme is the key's version, hashed in front of every key: a change to what a key holds is a new scheme, so no key
// of the old shape matches a key of the new. It ends in words for its change, so two branches that each raise it write
// different text and git stops at the merge. A number alone merges in silence, and two shapes of key share a scheme.
const Scheme = "adamic-unit-v7-guard-reads-apart"

// Select is which of the package's tests a unit runs. Both are empty when the unit runs the whole package.
type Select struct {
	Run  string `json:"run"`
	Skip string `json:"skip"`
}

// Parts is everything a unit's verdict depends on. Where a unit ran and which change asked for it are not here: they
// don't change what it computes.
type Parts struct {
	// Kind is what the unit is. The first cut keys test units alone, so it is "test".
	Kind    string `json:"kind"`
	Package string `json:"package"`
	Select  Select `json:"select"`
	Floor   Floor  `json:"floor"`
	// Closure is the hash of the package's closure files, each by name and value (closureOf), with the hash of its
	// modules (moduleKeyOf).
	Closure string `json:"closure"`
	// Reads is the hash of the package's reads, each by path and value (readsOf).
	Reads string `json:"reads"`
	// Folders is the hash of the names directly in the folder of each package its builds reach (foldersPart).
	Folders string `json:"folders"`
	// WholeTree is the git tree object of the judged tree, set when the floor keys the unit on the whole tree, so any
	// change to the tree moves the key. Empty, and so absent, on every other unit.
	WholeTree string `json:"wholeTree,omitempty"`
	// Tools names what runs the unit, each toolchain by its version or digest: go, clang, node, the wasi sdk, wasmtime
	// and the image the job runs in, as the caller knows them.
	Tools map[string]string `json:"tools"`
	// Environment is the unit's ADAMIC_ switches by value (Environment).
	Environment map[string]string `json:"environment"`
	// GateInputs is the hash of what judges the unit, at the commit the run judges: the step's recipe, and each path
	// whose change runs every test, steward's own code among them, by its git object. A change can't pass itself
	// through a gate it changed, since Loom reads those paths' list from landed main and gives it no pass to reuse.
	GateInputs string `json:"gateInputs"`
	// LaunchRuns is what the gate's declaration lets a launcher's unit run, sorted.
	LaunchRuns []string `json:"launchRuns"`
}

// canonical is the parts as the key hashes them: fields in the order Parts declares them, maps by sorted key, no
// insignificant whitespace, no HTML escaping, and an empty map or list written as {} or [], never null, so a unit
// with no switches and one with an absent map key the same.
func (parts Parts) canonical() ([]byte, error) {
	if parts.Tools == nil {
		parts.Tools = map[string]string{}
	}
	if parts.Environment == nil {
		parts.Environment = map[string]string{}
	}
	parts.LaunchRuns = slices.Sorted(slices.Values(parts.LaunchRuns))
	if parts.LaunchRuns == nil {
		parts.LaunchRuns = []string{}
	}
	return canonicalJson(parts)
}

// Key is sha256(Scheme + "\n" + canonical(parts)), 64 lowercase hex: the key a verdict is recorded under.
func (parts Parts) Key() (string, error) {
	canonical, canonicalError := parts.canonical()
	if canonicalError != nil {
		return "", canonicalError
	}
	sum := sha256.Sum256(append([]byte(Scheme+"\n"), canonical...))
	return hex.EncodeToString(sum[:]), nil
}

// canonicalJson is value as JSON without HTML escaping or a trailing newline.
func canonicalJson[Value Parts | [][2]string](value Value) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(value); encodeError != nil {
		return nil, encodeError
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// pairsHash is the sha256 of the pairs' canonical JSON, in the order given.
func pairsHash(pairs [][2]string) (string, error) {
	ordered := pairs
	if ordered == nil {
		ordered = [][2]string{}
	}
	canonical, canonicalError := canonicalJson(ordered)
	if canonicalError != nil {
		return "", canonicalError
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
