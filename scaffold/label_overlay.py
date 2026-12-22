"""Go's test log with the build that made each read, by the goroutine's profiler label (#hscj3j8). A probe, never landed.

`label_overlay.py <GOROOT> <folder>` writes the folder copies of three standard library files, and label-overlay.json, the
`go test -overlay` that names them. The installed go is never changed. Each copy differs by the text replaced below, and
text that isn't there exactly once stops the script, so a go that moved it fails here, not by a quiet log.

runtime/pprof/runtime.go: GoroutineLabel, the calling goroutine's label of a name. pprof sets labels and has no way to
    read them back outside its profiles.
testing/internal/testdeps/deps.go: the test log's writer puts `in <build>\\t<test>` before a read made under other labels
    than the one before it. A read in a build has the build's number, one hashed for a key `key`, and neither a test.
testing/testing.go: each test's goroutine is labelled with its test's name, unless a build started it.

A goroutine has the labels of the one that started it, so a build's own goroutines are heard as the build's. What isn't:
a file read once in a process, charged to the first that asks (probe.sh's Apart gives each test a process), a recipe's
own Go code, and what clang, node or go read as processes of their own.
"""
import json
import os
import sys

goroot, out = sys.argv[1:]


def changed(path, pairs):
    text = open(os.path.join(goroot, "src", path)).read()
    for old, new in pairs:
        if text.count(old) != 1:
            sys.exit("%s holds %r %d times, want once" % (path, old, text.count(old)))
        text = text.replace(old, new)
    target = os.path.join(out, path.replace("/", "_"))
    with open(target, "w") as file:
        file.write(text)
    return {os.path.join(goroot, "src", path): target}


replace = {}
replace.update(changed("runtime/pprof/runtime.go", [(
    "func runtime_getProfLabel() unsafe.Pointer\n",
    '''func runtime_getProfLabel() unsafe.Pointer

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
''')]))
replace.update(changed("testing/internal/testdeps/deps.go", [
    ("	set bool\n}\n", "	set bool\n	in  string\n}\n"),
    ('''	l.w.WriteString(op)
	l.w.WriteByte(' ')
''', '''	if in := pprof.GoroutineLabel("adamic-build") + "\\t" + pprof.GoroutineLabel("adamic-test"); in != l.in {
		l.in = in
		l.w.WriteString("in " + in + "\\n")
	}
	l.w.WriteString(op)
	l.w.WriteByte(' ')
'''),
]))
replace.update(changed("testing/testing.go", [
    ('	"runtime/debug"\n', '	"runtime/debug"\n	"runtime/pprof"\n'),
    ("	t.runner = callerName(0)\n\n	// When this goroutine is done", '''	t.runner = callerName(0)
	// A test started inside a build is that build's, so it keeps the label it was started with.
	if pprof.GoroutineLabel("adamic-build") == "" {
		pprof.SetGoroutineLabels(pprof.WithLabels(context.Background(), pprof.Labels("adamic-test", t.Name())))
	}

	// When this goroutine is done'''),
]))
with open(os.path.join(out, "label-overlay.json"), "w") as file:
    json.dump({"Replace": replace}, file)
