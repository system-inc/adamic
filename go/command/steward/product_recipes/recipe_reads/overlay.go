package recipe_reads

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// The kit hears each read by go's own test log, which says what a test's process opened and not what it opened it for.
// So the tests are built with a few files replaced (go test's -overlay), the installed go and the tree as they are:
// build_cache labels a build's goroutine with a number and writes what the build declares, go's testing labels each
// test's with its name, and the log's writer puts both, and the lines of this repository the read came through, before
// each read. A goroutine has the labels of the one that started it, so what a build starts is heard as the build's.

// A Patch is one file's replaced text: each old text, which the file holds exactly once, and the new one. A path is
// from go's src when goroot, and from the tree's root when not.
type Patch struct {
	path     string
	goroot   bool
	replaced [][2]string
}

//go:embed build_window.go.txt
var buildWindow string

// buildWindowPath is where the overlay adds buildWindow, a file the tree doesn't have.
const buildWindowPath = "go/compiler/build_cache/cover_build_window.go"

// localFilled is the line of build_cache that builds a product under its key, for this machine alone.
const localFilled = "\tproduct, built, filledError := " +
	"filled(filepath.Join(cache, \"local\", key), described, relocatingBuild)\n"

// KitPatches are what every run's tests are built with.
var KitPatches = []Patch{
	// pprof sets a goroutine's labels and has no way to read one back.
	{"runtime/pprof/runtime.go", true, [][2]string{{
		"func runtime_getProfLabel() unsafe.Pointer\n",
		`func runtime_getProfLabel() unsafe.Pointer

// GoroutineLabel is the calling goroutine's label named key, "" when it has none.
func GoroutineLabel(key string) string {
	labels := (*labelMap)(runtime_getProfLabel())
	if labels == nil {
		return ""
	}
	for _, each := range labels.Set.List {
		if each.Key == key {
			return each.Value
		}
	}
	return ""
}
`,
	}}},
	{"testing/internal/testdeps/deps.go", true, [][2]string{
		{"\t\"regexp\"\n\t\"runtime/pprof\"\n", "\t\"regexp\"\n\t\"runtime\"\n\t\"runtime/pprof\"\n\t\"strconv\"\n"},
		{"\tset bool\n}\n", "\tset bool\n\tin  string\n}\n"},
		{
			"\tl.w.WriteString(op)\n\tl.w.WriteByte(' ')\n",
			`	build := pprof.GoroutineLabel("adamic-build")
	in := build + "\t" + pprof.GoroutineLabel("adamic-test") + "\t"
	if build != "key" && op != "getenv" {
		in += adamicFrames()
	}
	if in != l.in {
		l.in = in
		l.w.WriteString("in " + in + "\n")
	}
	l.w.WriteString(op)
	l.w.WriteByte(' ')
`,
		},
		{
			"var log testLog\n",
			`var log testLog

// adamicFrames are the calling goroutine's lines in adamic, the nearest first, each its function and its file's line.
func adamicFrames() string {
	callers := make([]uintptr, 64)
	frames := runtime.CallersFrames(callers[:runtime.Callers(1, callers)])
	said := ""
	for {
		frame, more := frames.Next()
		if name, ours := strings.CutPrefix(frame.Function, "github.com/system-inc/adamic/"); ours {
			said += name + " " + frame.File + ":" + strconv.Itoa(frame.Line) + ";"
		}
		if !more {
			return said
		}
	}
}
`,
		},
	}},
	{"testing/testing.go", true, [][2]string{
		{"\t\"runtime/debug\"\n", "\t\"runtime/debug\"\n\t\"runtime/pprof\"\n"},
		{
			"\tt.runner = callerName(0)\n\n\t// When this goroutine is done",
			`	t.runner = callerName(0)
	// A test started inside a build is that build's, so it keeps the label it was started with.
	if pprof.GoroutineLabel("adamic-build") == "" {
		pprof.SetGoroutineLabels(pprof.WithLabels(context.Background(), pprof.Labels("adamic-test", t.Name())))
	}

	// When this goroutine is done`,
		},
	}},
	{"go/compiler/build_cache/buildcache.go", false, [][2]string{
		{
			"relocatingBuild := relocating(inputs, nameKey, build)\n",
			"coverKey, relocatingBuild := coverWindowed(inputs, relocating(inputs, nameKey, build))\n",
		},
		{
			localFilled,
			"\t*coverKey = key\n" + localFilled,
		},
	}},
	// An archive is looked up once a process, so only the build that asked first would be heard to read it.
	{"go/compiler/native_runtime/library.go", false, [][2]string{{
		"\t\treturn supplied.library, supplied.supplyError\n",
		"\t\tos.Stat(supplied.library)\n\t\treturn supplied.library, supplied.supplyError\n",
	}}},
	{"go/compiler/build_cache/trace.go", false, [][2]string{{
		"\tif traceDirectory() == \"\" {\n\t\tcompute()\n\t\treturn\n\t}\n",
		"\tif traceDirectory() == \"\" {\n\t\tcoverLabelled(\"key\", compute)\n\t\treturn\n\t}\n",
	}}},
}

// GoRoot is where the go a command finds keeps its source, which a test binary built with -trimpath can't say of
// itself.
func GoRoot() (string, error) {
	said, runError := exec.Command("go", "env", "GOROOT").Output()
	if runError != nil {
		return "", fmt.Errorf("go env GOROOT: %w", runError)
	}
	return strings.TrimSpace(string(said)), nil
}

// LayOverlay writes each patched file into folder, with those added beside them by their paths from root, with the
// file that says what it replaces, and answers that file's path. A text that isn't there exactly once is an error that
// names it, so a go or a build_cache that moved it stops the kit, which would otherwise hear less than it says.
func LayOverlay(
	goroot string,
	root string,
	folder string,
	patches []Patch,
	added map[string]string,
) (string, error) {
	if makeError := os.MkdirAll(folder, 0o755); makeError != nil {
		return "", makeError
	}
	replaced := map[string]string{}
	lay := func(path string, text string) error {
		target := filepath.Join(folder, fmt.Sprintf("%d-%s", len(replaced), filepath.Base(path)))
		replaced[path] = target
		return os.WriteFile(target, []byte(text), 0o644)
	}
	for _, each := range patches {
		from, whose := filepath.Join(root, filepath.FromSlash(each.path)), "this tree"
		if each.goroot {
			from, whose = filepath.Join(goroot, "src", filepath.FromSlash(each.path)), "the go at "+goroot
		}
		source, readError := os.ReadFile(from)
		if readError != nil {
			return "", readError
		}
		text := string(source)
		for _, pair := range each.replaced {
			if held := strings.Count(text, pair[0]); held != 1 {
				return "", fmt.Errorf("%s of %s holds this text %d times, and the kit that hears a recipe's reads "+
					"replaces it where it's there once, so go/command/steward/product_recipes/recipe_reads must be "+
					"brought to it: %q", each.path, whose, held, pair[0])
			}
			text = strings.Replace(text, pair[0], pair[1], 1)
		}
		if layError := lay(from, text); layError != nil {
			return "", layError
		}
	}
	if layError := lay(filepath.Join(root, filepath.FromSlash(buildWindowPath)), buildWindow); layError != nil {
		return "", layError
	}
	for _, path := range slices.Sorted(maps.Keys(added)) {
		if layError := lay(filepath.Join(root, filepath.FromSlash(path)), added[path]); layError != nil {
			return "", layError
		}
	}
	named, encodeError := json.Marshal(map[string]map[string]string{"Replace": replaced})
	if encodeError != nil {
		return "", encodeError
	}
	overlay := filepath.Join(folder, "overlay.json")
	return overlay, os.WriteFile(overlay, named, 0o644)
}
