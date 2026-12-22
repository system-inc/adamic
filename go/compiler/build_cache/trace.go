package build_cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
)

// A traced build is Workshop's (#vt46geg): cmd/traced runs a command under strace -f with ADAMIC_BUILD_TRACE naming
// a directory, and every process under it that builds a product marks the build in the trace and writes it to the
// directory's journal. When the command ends, Settle reads the trace, gives each build the reads of its process and
// the processes it started, up to the build's end, and records the read set that becomes the product's key. Only a
// settled build is placed under its key, so only a traced build is found by a read set.
//
// A marker is a failed access of /adamic-trace/<event>/<id>: it prints in the trace beside the thread that made it and
// changes nothing else. Keying (hashing read sets and declared files, go list, go env, a tool's report, git ls-files)
// runs locked to one thread between key-begin and key-end, so what a key reads is never counted as what a build reads.
const traceMarker = "/adamic-trace/"

// traceDirectory is ADAMIC_BUILD_TRACE: the directory of the trace this process runs under, or "" when untraced.
func traceDirectory() string {
	return os.Getenv("ADAMIC_BUILD_TRACE")
}

func mark(event, id string) {
	if traceDirectory() != "" {
		// Ignored: the marker is this call, which strace prints beside the thread whatever it returns; no
		// /adamic-trace exists, so the access failing is the marker working, and Settle reads only the printed line.
		syscall.Access(traceMarker+event+"/"+id, 0)
	}
}

// Keying runs compute as key-time work, as build_cache's own key computation runs: under Workshop's trace nothing it
// reads enters a product's read set. It is for answers that can't change a product's bytes (a commit check, a clean
// status), never for what a build reads, such as a listing of the files it compiles (#1p6sent).
func Keying(compute func()) {
	keying(compute)
}

// Tracing reports whether this process runs under Workshop's trace (ADAMIC_BUILD_TRACE), where what a build reads
// becomes its key: a caller that lists the tree inside a build walks it then, so the trace records each listing.
func Tracing() bool {
	return traceDirectory() != ""
}

// keyingNow is how many traced keyings this process is running: a test asks it whether a look ran as keying.
var keyingNow atomic.Int64

// keying runs compute on one thread between a key-begin and a key-end marker; the processes it starts are its own.
func keying(compute func()) {
	if traceDirectory() == "" {
		labelled("key", compute)
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mark("key-begin", "-")
	defer mark("key-end", "-")
	keyingNow.Add(1)
	defer keyingNow.Add(-1)
	compute()
}

// The make files run what they look up about this machine as keying, and journal a product they read as found, through
// these hooks (make_relative.go).
func init() {
	asKeying = keying
	foundProduct = func(nameKey, directory string) {
		journal(journalEntry{Event: "found", NameKey: nameKey, Directory: directory})
	}
}

var builds atomic.Int64

// traced runs a product's build between build-begin and build-end markers naming it, and returns the build's id.
func traced(nameKey string, build func() error) (string, error) {
	id := fmt.Sprintf("%s.%d.%d", nameKey[:16], os.Getpid(), builds.Add(1))
	mark("build-begin", id)
	defer mark("build-end", id)
	return id, build()
}

// A journalEntry is one line of a trace's journal: a process that keys products (its executable and the package and
// tags it was built from, Settle's recipe), a product it found (by name key and directory, so reads under that
// directory are reads of that product), or a product it built inside a marked build.
type journalEntry struct {
	Event      string   `json:"event"`
	Process    int      `json:"process"`
	Executable string   `json:"executable,omitempty"`
	Package    string   `json:"package,omitempty"`
	Settings   []string `json:"settings,omitempty"`
	Build      string   `json:"build,omitempty"`
	NameKey    string   `json:"nameKey,omitempty"`
	Name       string   `json:"name,omitempty"`
	Directory  string   `json:"directory,omitempty"`
	Inputs     string   `json:"inputs,omitempty"`
	Declared   []string `json:"declared,omitempty"`
	Root       string   `json:"root,omitempty"`
	// Lean is a built product whose build takes nothing from its caller but its Inputs (LeanProduct): Settle keys it by
	// its window and its declared files, never by what its process read before it.
	Lean bool `json:"lean,omitempty"`
	// LeanCaller is a lean build's caller outside build_cache (leanBuild), by import path: its package's code is the
	// build's, keyed in its recipe (leanRecipeOf). Empty for build_cache's own lean builds.
	LeanCaller string `json:"leanCaller,omitempty"`
	// Handed and Temporary are a LeanProductOf build's handed paths, as absolute roots, and its process's temporary
	// directory: the places a read of its may not be keyed under by its spelling (refusedHandedRead). Temporary is
	// empty for every other build.
	Handed    []string `json:"handed,omitempty"`
	Temporary string   `json:"temporary,omitempty"`
	// Modules are a go request's modules, when its key holds them by their entries (Inputs.Modules): its lean window
	// is narrowed to them (measured).
	Modules *ModuleInputs `json:"modules,omitempty"`
}

var journalProcess sync.Once

// journal appends entry to the trace's journal, after this process's own entry. One write per line, appended, so
// processes sharing a journal never interleave inside a line. A journal that can't be written is a lost trace: Settle
// refuses what it can't place.
func journal(entry journalEntry) {
	directory := traceDirectory()
	if directory == "" {
		return
	}
	journalProcess.Do(func() {
		own := journalEntry{Event: "process", Process: os.Getpid()}
		// A process that can't name its executable journals none: Settle reads one only when it is there.
		if executable, executableError := os.Executable(); executableError == nil {
			own.Executable = executable
		}
		if info, ok := debug.ReadBuildInfo(); ok {
			own.Package = info.Path
			for _, setting := range info.Settings {
				own.Settings = append(own.Settings, setting.Key+"="+setting.Value)
			}
		}
		appendJournal(directory, own)
	})
	entry.Process = os.Getpid()
	appendJournal(directory, entry)
}

func appendJournal(directory string, entry journalEntry) {
	line, encodeError := json.Marshal(entry)
	if encodeError != nil {
		return
	}
	file, openError := os.OpenFile(
		filepath.Join(directory, "journal.jsonl"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0o644,
	)
	if openError != nil {
		return
	}
	_, writeError := file.Write(append(line, '\n'))
	if lost := errors.Join(writeError, file.Close()); lost != nil {
		// Settle refuses a build whose entry is lost; the build log says which entry and why.
		note("trace journal %s lost its %s entry: %v", directory, entry.Event, lost)
	}
}

// pendingDirectory holds the products this trace built and hasn't settled yet, by name key: every process under the
// same trace finds them there, and nothing outside it ever does.
func pendingDirectory(cache string) string {
	return filepath.Join(cache, "pending", filepath.Base(traceDirectory()))
}
