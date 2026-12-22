"""Go's test log with the build that made each read, by the goroutine's profiler label (#hscj3j8). A probe, never landed.

Writes copies of two standard library files and the overlay that names them: runtime/pprof says a goroutine's own label,
and the test log's writer puts `in <label>` before a read made under another label than the one before it.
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
