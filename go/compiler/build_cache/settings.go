package build_cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// appleBindings is the setting whose value is a directory a lowering reads, held by its files as well as its path.
const appleBindings = "ADAMIC_APPLE_BINDINGS"

// keyedSettings are the ADAMIC_ variables that change what a build makes: the program region and the ownership query
// change what lower lowers a program to, native builds a program as split C units under the third, and the last names
// the Apple bindings a program is lowered against. Every product's key and name key hold each that is set (settings),
// whatever its recipe declares, so no recipe can forget one, a program lowered before its build is asked for is held
// too, and so is what a child given the whole environment reads. With none set, a key holds no line of them. A product
// no setting can reach says so, setting by setting (Inputs.Unreached), and holds the rest.
var keyedSettings = []string{
	"ADAMIC_PROGRAM_REGION",
	"ADAMIC_OWNERSHIP_QUERY",
	"ADAMIC_NATIVE_SPLIT",
	appleBindings,
}

// unkeyedSettings are the other ADAMIC_ variables the compiler, its command and go/internal read outside their tests,
// each with why it changes no product. TestEverySettingReadIsKeyedOrExplained holds the two lists to what the source
// reads.
var unkeyedSettings = map[string]string{
	"ADAMIC_BIN":                  "is where `adamic upgrade` links the release it lays, and no build runs an upgrade",
	"ADAMIC_BUILD_AUDIT":          "has a product the store holds built again to compare, and changes none",
	"ADAMIC_BUILD_AUDIT_KEYS":     "names the keys ADAMIC_BUILD_AUDIT rebuilds",
	"ADAMIC_BUILD_CACHE":          "says whether products are read, built or only found, never what one holds",
	"ADAMIC_BUILD_CACHE_DIR":      "is where products are kept, <build cache> in every key",
	"ADAMIC_BUILD_INPUTS":         "names a file go's inputs were listed into, each keyed by what it says",
	"ADAMIC_BUILD_INPUTS_RECORD":  "is where that file is written",
	"ADAMIC_BUILD_LEAN":           "turns off keying a lean build by its recipe, so its key holds more and never less",
	"ADAMIC_BUILD_LOG":            "is where timings and notes are written, which nothing builds from",
	"ADAMIC_BUILD_OUTPUT_DIR":     "is where new products are written, <build cache> in every key",
	"ADAMIC_BUILD_RESOLVED":       "names the products a unit was already answered, each by the key it was built under",
	"ADAMIC_BUILD_STORE":          "is the store products are fetched from, each by its key",
	"ADAMIC_BUILD_STORE_RESOLVED": "is that store's address, looked up already",
	"ADAMIC_BUILD_STORE_TRUST":    "says which of the store's products may be taken, never what one holds",
	"ADAMIC_BUILD_TRACE":          "has a build's reads traced, and its key made from them",
	"ADAMIC_CC_JOBSERVER":         "bounds how many C compiles run at once, never what they make",
	"ADAMIC_CHILD_DEADLINE":       "ends a command early, which fails the build that runs it",
	"ADAMIC_CSS_FIXTURES":         "is where the image lays a checkout git may read though root owns it",
	"ADAMIC_CYCLE_LEDGER_ROOT":    "is where the image lays a checkout git may read though root owns it",
	"ADAMIC_GATE_UNCACHED":        "leaves the cache of split units alone, so each is compiled afresh",
	"ADAMIC_HOUSE_VALUES":         "hands a key the machine's files already valued, each in the key by that value",
	"ADAMIC_INSTALL_ROOT":         "is where `adamic upgrade` lays a release, and no build runs an upgrade",
	"ADAMIC_NATIVE_JOBS":          "is how many units clang compiles at once, never how a program is split into them",
	"ADAMIC_NATIVE_OBJECT_TRUST":  "says whether main.c's object may come from a cache that keys all it holds",
	"ADAMIC_NATIVE_UNIT_CACHE":    "turns off the cache of split units, which holds each by all it is made from",
	"ADAMIC_NATIVE_UNIT_CHECK":    "says how often a cached unit is compiled again to compare",
	"ADAMIC_ORACLE_WASI":          "says whether the WebAssembly archives are built at all, each under its own flags",
	"ADAMIC_RELEASES":             "is where `adamic upgrade` gets a release, and no build runs an upgrade",
	"ADAMIC_SANDBOX":              "refuses a tool that isn't declared, and changes none that is",
	"ADAMIC_TOOLS":                "is where tools are found, each held by its own report, and <tools> in every key",
	"ADAMIC_TRACE_REPORT":         "is where a trace's verdict is written",
	"ADAMIC_TRACE_RETIRE":         "names old traces whose read sets are let go, so a product is built again",
	"ADAMIC_TRACE_TEST_KEY":       "names the test whose own reads a trace records",
	"ADAMIC_TRACE_TREE_STATE":     "names the tree's state as a trace began, which refuses products and makes none",
	"ADAMIC_TSGO_PROFILE":         "is where the checker writes a profile as it runs, which nothing builds from",
	"ADAMIC_TYPESCRIPT_SOURCE":    "is where a pinned checkout is laid, and a product holds its commit",
}

// settings hands field a line for each of keyedSettings the environment sets and unreached doesn't name, a set and
// empty one told from an unset one: its name and its value, as portable spells it, and for the Apple bindings'
// directory what its files hold.
func settings(root string, unreached map[string]string, field func(kind, value string)) {
	for _, name := range keyedSettings {
		value, isSet := os.LookupEnv(name)
		if _, cannotReach := unreached[name]; cannotReach || !isSet {
			continue
		}
		field("setting", name+"="+portable(root, value))
		if name == appleBindings && value != "" {
			field("setting's files", directoryValue(value))
		}
	}
}

// directoryValue is what the files under directory hold, each by its path from it, or why they can't be read, which no
// key of a directory that reads holds.
func directoryValue(directory string) string {
	hash := sha256.New()
	walkError := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil || !entry.Type().IsRegular() {
			return pathError
		}
		relative, relativePathError := filepath.Rel(directory, path)
		if relativePathError != nil {
			return relativePathError
		}
		contents, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		fmt.Fprintf(hash, "%q %x\n", filepath.ToSlash(relative), sha256.Sum256(contents))
		return nil
	})
	if walkError != nil {
		return "unread: " + walkError.Error()
	}
	return hex.EncodeToString(hash.Sum(nil))
}
