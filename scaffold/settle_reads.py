"""Each read of a settle's test logs held to the builds open when it was made (#hscj3j8). A probe, never landed."""
import collections
import json
import os
import posixpath
import re
import sys

folder, root, tracked = sys.argv[1:]
tracked = set(line.rstrip("\n") for line in open(tracked))
directories = set()
for path in tracked:
    while "/" in path:
        path = path.rsplit("/", 1)[0]
        directories.add(path)
OPENS, ENDS = "getenv ADAMIC_BUILD_OPENS ", "getenv ADAMIC_BUILD_ENDS "


def declares(files, path):
    return any(path == each or path.startswith(each.rstrip("/") + "/") or each in (".", "") for each in files)


def family(name):
    return re.sub(r"[0-9a-f]{8,}|\d+", "#", name.split(":")[0].split(" go/")[0])[:70]


builds = collections.Counter()
nofiles = collections.Counter()
held = outside = 0
depths = collections.Counter()
alone = collections.defaultdict(set)
among = collections.defaultdict(set)
size = lines_read = 0
for log in sorted(os.listdir(folder)):
    path = os.path.join(folder, log)
    size += os.path.getsize(path)
    package = log.rsplit("-", 1)[0].replace("+", "/")
    working = posixpath.join(root, package)
    windows = {}
    seen = set()
    for line in open(path, errors="replace"):
        lines_read += 1
        line = line.rstrip("\n")
        if line.startswith(OPENS):
            opened = json.loads(line[len(OPENS):])
            windows[opened["window"]] = (opened["name"], opened["files"] or [])
            builds[family(opened["name"])] += 1
            nofiles[family(opened["name"])] += not opened["files"]
            seen = set()
            continue
        if line.startswith(ENDS):
            windows.pop(int(line[len(ENDS):]), None)
            seen = set()
            continue
        kind, _, name = line.partition(" ")
        if kind == "chdir":
            working = posixpath.normpath(posixpath.join(working, name))
            seen = set()
            continue
        if kind not in ("open", "stat") or line in seen:
            continue
        seen.add(line)
        full = posixpath.normpath(posixpath.join(working, name))
        if not full.startswith(root + "/"):
            continue
        relative = full[len(root) + 1:]
        if relative not in tracked:
            continue
        if not windows:
            outside += 1
            continue
        depths[min(len(windows), 9)] += 1
        if any(declares(files, relative) for _, files in windows.values()):
            held += 1
            continue
        if len(windows) == 1:
            product, _ = next(iter(windows.values()))
            alone[family(product)].add((relative, kind, product))
        else:
            among[relative].add(tuple(sorted({family(product) for product, _ in windows.values()}))[:6])
print("logs %d bytes, %d lines; %d builds of %d families" % (size, lines_read, sum(builds.values()), len(builds)))
print("reads of tracked files outside any build %d; inside one %d held" % (outside, held))
print("builds open at once, by reads:", sorted(depths.items()))
print("products that declare no file:", +nofiles)
print("ALONE: reads no declaration holds, with one build open, so it made them")
for name, found in sorted(alone.items(), key=lambda item: -len(item[1])):
    files = sorted({(path, kind) for path, kind, _ in found})
    print("  %s: %d products, %d files: %s" % (name, len({p for _, _, p in found}), len({p for p, _ in files}),
                                               ", ".join("%s %s" % (kind, path) for path, kind in files[:7])))
print("AMONG: files read with several builds open, none declaring them: %d files" % len(among))
groups = collections.Counter()
example = {}
for path, sets in among.items():
    key = posixpath.dirname(path)
    groups[key] += 1
    example[key] = (path, sorted(sets)[0])
for key, count in groups.most_common(40):
    print("  %d in %s, such as %s among %s" % (count, key, example[key][0].rsplit("/", 1)[-1], ", ".join(example[key][1])))
