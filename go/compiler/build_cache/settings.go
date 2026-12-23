package build_cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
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

// archiveName is the one name of the native runtime's archives, the products no setting reaches.
const archiveName = "native-runtime"

// unreachedOf are the settings a key of inputs leaves out: what an archive says can't reach it, and nothing for a
// product of any other name, so one whose inputs begin as an archive's holds every setting all the same.
func unreachedOf(inputs Inputs) map[string]string {
	if inputs.Name != archiveName {
		return nil
	}
	return inputs.Unreached
}

// refusedUnreached refuses inputs that say a setting can't reach their product when it's no archive, as one whose
// inputs begin as an archive's says without having proven it. Its keys hold every setting whatever it says
// (unreachedOf), and this says so where it's written.
func refusedUnreached(inputs Inputs) error {
	if len(inputs.Unreached) == 0 || inputs.Name == archiveName {
		return nil
	}
	return fmt.Errorf("product %s says a setting can't reach it, which only the native runtime's archives (%s) have "+
		"proven: take Unreached out of its Inputs", inputs.Name, archiveName)
}

// unkeyedSettings are the other ADAMIC_ variables the compiler, its command, go/internal and the C runtime read outside
// their tests, each with why it changes no product. TestEverySettingReadIsKeyedOrExplained holds the two lists to what
// the source reads.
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
	"ADAMIC_LEAK_CHECK":           "has a built program say it exited on purpose, on stderr, which no product keeps",
	"ADAMIC_NATIVE_JOBS":          "is how many units clang compiles at once, never how a program is split into them",
	"ADAMIC_NATIVE_OBJECT_TRUST":  "says whether main.c's object may come from a cache that keys all it holds",
	"ADAMIC_NATIVE_UNIT_CACHE":    "turns off the cache of split units, which holds each by all it is made from",
	"ADAMIC_NATIVE_UNIT_CHECK":    "says how often a cached unit is compiled again to compare",
	"ADAMIC_ORACLE_WASI":          "says whether the WebAssembly archives are built at all, each under its own flags",
	"ADAMIC_RELEASES":             "is where `adamic upgrade` gets a release, and no build runs an upgrade",
	"ADAMIC_SANDBOX":              "refuses a tool that isn't declared, and changes none that is",
	"ADAMIC_TAG_FIXED_TRACE":      "has the fixed-tag proof print each stop on stderr once its answer is kept",
	"ADAMIC_THREADS":              "is how many workers a built program runs, never what one that ends well prints",
	"ADAMIC_TOOLS":                "is where tools are found, each held by its own report, and <tools> in every key",
	"ADAMIC_TRACE_REPORT":         "is where a trace's verdict is written",
	"ADAMIC_TRACE_RETIRE":         "names old traces whose read sets are let go, so a product is built again",
	"ADAMIC_TRACE_TEST_KEY":       "names the test whose own reads a trace records",
	"ADAMIC_TRACE_TREE_STATE":     "names the tree's state as a trace began, which refuses products and makes none",
	"ADAMIC_TSAN_PERTURB":         "slows a built program's workers under ThreadSanitizer, in that build alone",
	"ADAMIC_TSGO_PROFILE":         "is where the checker writes a profile as it runs, which nothing builds from",
	"ADAMIC_TSGO_TIMING":          "has a built program say on stderr how long the checker took, kept by no product",
	"ADAMIC_TYPESCRIPT_SOURCE":    "is where a pinned checkout is laid, and a product holds its commit",
	"ADAMIC_WASI_CWD":             "is the folder a WebAssembly program starts in, which what runs one names",
}

// settings hands field a line for each of keyedSettings the environment sets and unreached doesn't name, a set and
// empty one told from an unset one: its name and its value, as portable spells it, and for the Apple bindings'
// directory what its files hold. Its error is a directory that can't be read, which no key can stand for: a key that
// held the error's words would be the same after every later edit.
func settings(root string, unreached map[string]string, field func(kind, value string)) error {
	for _, name := range keyedSettings {
		value, isSet := os.LookupEnv(name)
		if _, cannotReach := unreached[name]; cannotReach || !isSet {
			continue
		}
		field("setting", name+"="+portable(root, value))
		if name == appleBindings && value != "" {
			files, directoryError := directoryValue(value)
			if directoryError != nil {
				return unreadFolder(name, value, directoryError)
			}
			field("setting's files", files)
		}
	}
	return nil
}

// machineFields hands field what a key of inputs holds of the machine that builds it: its settings, but those the
// inputs say can't reach it, and the WASI sysroot's files for a product built for WebAssembly.
func machineFields(root string, inputs Inputs, field func(kind, value string)) error {
	if settingsError := settings(root, unreachedOf(inputs), field); settingsError != nil {
		return settingsError
	}
	return sysrootField(inputs, field)
}

// refusedMachine refuses inputs whose key would hold a folder of the machine that can't be read (machineFields), before
// a name key, which has no error to give, is made of it.
func refusedMachine(root string, inputs Inputs) error {
	return machineFields(root, inputs, func(string, string) {
		// Only whether each folder reads is asked here, and never what it holds.
	})
}

// unreadFolder says the folder a setting names can't be read, so no product it reaches can be keyed.
func unreadFolder(name string, folder string, readError error) error {
	return fmt.Errorf("%s names %s, which can't be read whole, so no key can hold it: %w", name, folder, readError)
}

// directoryValue is what the files under directory hold, each by its path from it.
func directoryValue(directory string) (string, error) {
	files, filesError := DirectoryFiles(directory)
	if filesError != nil {
		return "", filesError
	}
	hash := sha256.New()
	for _, file := range files {
		fmt.Fprintf(hash, "%q %x\n", file.Path, file.Sum)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
