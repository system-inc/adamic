"""Every read of a tracked file in the settle's test logs, by the build or the test that made it, held to what the build
declares (#hscj3j8). A probe, never landed. `reads.py <logs> <root> <tracked files> <out folder> <Undeclared|Declared>`:
the last says how the controls must come out, and any argument after it is the start of a product's name, whose controls
alone are asked. A control is NotBuilt, NeverHeard (built, and not heard to read its file), Undeclared or Declared."""
import collections
import json
import os
import posixpath
import re
import sys

folder, root, tracked, out, expected = sys.argv[1:6]
only = sys.argv[6:]  # the products whose controls are asked, by the start of their names, or none for all
tracked = set(line.rstrip("\n") for line in open(tracked))
OPENS, ASKED = "getenv ADAMIC_BUILD_OPENS ", "getenv ADAMIC_BUILD_ASKED "
# A product and a file its recipe reads: each must be built here, and its read come out as expected says.
CONTROLS = [("flow corpus lowering ../../tests/oracle/testdata/generators_several/settle_control.a",
             "go/tests/oracle/testdata/generators_several/settle_control.a"),
            ("record-union-slots", "go/tests/oracle/testdata/records_union_null.a"),
            ("record-union-slots", "go/tests/oracle/testdata/records_union_presence.a")]


def declares(files, path):
    return any(path == each or path.startswith(each.rstrip("/") + "/") for each in files)


def family(name):
    return re.sub(r"[0-9a-f]{8,}|\d+", "#", re.split(r":| go/| \./| testdata/| \.\./", name)[0])[:60]


def related(asker, reader):
    return asker == reader or asker.startswith(reader + "/") or reader.startswith(asker + "/")


classes = collections.Counter()
built = collections.Counter()
askers = collections.defaultdict(set)
inside, before = collections.defaultdict(set), collections.defaultdict(set)
loose = collections.defaultdict(set)
heard = collections.defaultdict(set)
for log in sorted(os.listdir(folder)):
    package = log.split("-", 1)[0].replace("+", "/") if "_Test" in log else log.rsplit("-", 1)[0].replace("+", "/")
    working = posixpath.join(root, package)
    windows, build, test, seen, waiting = {}, "", "", set(), {}
    for line in open(os.path.join(folder, log), errors="replace"):
        line = line.rstrip("\n")
        kind, _, name = line.partition(" ")
        if kind == "in":
            build, _, test = name.partition("\t")
        elif line.startswith(OPENS):
            opened = json.loads(line[len(OPENS):])
            windows[str(opened["window"])] = (opened["name"], opened["files"] or [])
            built[(package, opened["name"])] += 1
            askers[(package, opened["name"])].add(opened["asker"])
        elif line.startswith(ASKED):
            opened = json.loads(line[len(ASKED):])
            for reader, files in waiting.items():
                if test and related(test, reader):
                    for path in files:
                        files[path] = True
                        if not declares(opened["files"] or [], path):
                            before[(package, opened["name"])].add(path)
        elif kind == "chdir":
            working = posixpath.normpath(posixpath.join(working, name))
            seen = set()
        elif kind in ("open", "stat") and (build, test, line) not in seen:
            seen.add((build, test, line))
            full = posixpath.normpath(posixpath.join(working, name))
            if not full.startswith(root + "/") or full[len(root) + 1:] not in tracked:
                continue
            path = full[len(root) + 1:]
            if build == "key":
                classes["keying"] += 1
            elif build in windows:
                product, files = windows[build]
                heard[(package, product)].add(path)
                if declares(files, path):
                    classes["in a build that declares it"] += 1
                else:
                    classes["in a build that doesn't"] += 1
                    inside[(package, product)].add(path)
            elif build:
                sys.exit("%s: a read in a build %r that never opened: %s" % (log, build, line))
            elif test:
                waiting.setdefault(test, {}).setdefault(path, False)
                classes["by a test, in no build"] += 1
            else:
                classes["by no build and no test"] += 1
                loose[(package, "no test")].add(path)
    for reader, files in waiting.items():
        for path, handed in files.items():
            if not handed:
                loose[(package, reader.split("/")[0])].add(path)
if not built:
    sys.exit("the logs hold no build")
print("%d builds of %d products" % (sum(built.values()), len(built)))
for name, count in classes.most_common():
    print("reads %s: %d" % (name, count))
for title, found, file in (("UNDECLARED, read in the build", inside, "inside.tsv"),
                           ("BEFORE, read by the test that asked for the build, and not declared", before, "before.tsv"),
                           ("LOOSE, read by a test with no build after it, or by no test", loose, "loose.tsv")):
    print("%s: %d with %d files" % (title, len(found), len({p for files in found.values() for p in files})))
    groups = collections.defaultdict(lambda: [0, set()])
    with open(os.path.join(out, file), "w") as written:
        for (package, name), files in sorted(found.items()):
            groups[(package, family(name))][0] += 1
            groups[(package, family(name))][1].update(files)
            for path in sorted(files):
                written.write("%s\t%s\t%s\n" % (package, name, path))
    for (package, name), (count, files) in sorted(groups.items(), key=lambda item: -len(item[1][1]))[:40]:
        print("  %s | %s | %d, %d files: %s" % (package, name, count, len(files), ", ".join(sorted(files)[:3])))
with open(os.path.join(out, "built.tsv"), "w") as written:
    for (package, name), count in sorted(built.items()):
        written.write("%s\t%s\t%d\n" % (package, name, count))
with open(os.path.join(out, "askers.tsv"), "w") as written:
    for (package, name), asking in sorted(askers.items()):
        for each in sorted(asking):
            written.write("%s\t%s\t%s\t%d\n" % (package, name, each, len(inside.get((package, name), ()))))
wrong = 0
for product, path in CONTROLS:
    if only and not any(product.startswith(name) for name in only):
        continue
    ran = [key for key in built if key[1] == product]
    said = "NotBuilt" if not ran else "Undeclared" if any(path in inside[key] for key in ran) else "Declared"
    if said == "Declared" and not any(path in heard[key] for key in ran):
        said = "NeverHeard"
    print("control %s, %s: %s, want %s" % (product, path, said, expected))
    wrong += said != expected
sys.exit(1 if wrong else 0)
