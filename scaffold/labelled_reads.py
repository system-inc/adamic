"""Each read a build made, by its label in the settle's test logs, held to what that build declares (#hscj3j8). A probe,
never landed. `labelled_reads.py <logs> <root> <tracked files> [<out>]`: every finding goes to out, a line each."""
import collections
import json
import os
import posixpath
import re
import sys
import time

began = time.time()
folder, root, tracked = sys.argv[1:4]
tracked = set(line.rstrip("\n") for line in open(tracked))
OPENS = "getenv ADAMIC_BUILD_OPENS "
MODULES = {"go.mod", "go.sum", "go.work", "go.work.sum"}


def declares(files, path):
    return any(path == each or path.startswith(each.rstrip("/") + "/") for each in files)


def family(name):
    return re.sub(r"[0-9a-f]{8,}|\d+", "#", re.split(r":| go/| \./", name)[0])[:60]


held = apart = unlabelled = size = 0
builds = {}
found = collections.defaultdict(lambda: collections.defaultdict(set))
modules = collections.Counter()
for log in sorted(os.listdir(folder)):
    path = os.path.join(folder, log)
    size += os.path.getsize(path)
    package = log.rsplit("-", 1)[0].replace("+", "/")
    working = posixpath.join(root, package)
    windows, label, seen = {}, "", set()
    for line in open(path, errors="replace"):
        line = line.rstrip("\n")
        kind, _, name = line.partition(" ")
        if kind == "in":
            label = name
            continue
        if line.startswith(OPENS):
            opened = json.loads(line[len(OPENS):])
            windows[str(opened["window"])] = (opened["name"], opened["files"] or [])
            builds[(log, opened["window"])] = opened["name"]
            continue
        if kind == "chdir":
            working = posixpath.normpath(posixpath.join(working, name))
            seen = set()
            continue
        if kind not in ("open", "stat") or (label, line) in seen:
            continue
        seen.add((label, line))
        full = posixpath.normpath(posixpath.join(working, name))
        if not full.startswith(root + "/") or full[len(root) + 1:] not in tracked:
            apart += 1
            continue
        relative = full[len(root) + 1:]
        if label not in windows:
            unlabelled += 1
            continue
        product, files = windows[label]
        if declares(files, relative):
            held += 1
        elif relative in MODULES or posixpath.basename(relative) in MODULES:
            modules[family(product)] += 1
        else:
            found[(package, family(product))][product].add((relative, kind))
total = {(product, path) for names in found.values() for product, reads in names.items() for path, _ in reads}
print("logs %d bytes; %d builds, %d products by name; read in %.1f s" % (size, len(builds), len(set(builds.values())),
                                                                       time.time() - began))
print("reads in builds: %d held, %d undeclared over %d products in %d families; %d of module files apart" % (
    held, len(total), len({p for p, _ in total}), len(found), sum(modules.values())))
print("reads of tracked files in no build %d, reads of anything else %d" % (unlabelled, apart))
for (package, name), products in sorted(found.items(), key=lambda item: -sum(len(r) for r in item[1].values())):
    files = {path for reads in products.values() for path, _ in reads}
    example = sorted(products.items())[0]
    print("%s | %s | %d products, %d files | %s <- %s" % (package, name, len(products), len(files), example[0][:90],
                                                         ", ".join("%s %s" % (k, p) for p, k in sorted(example[1])[:4])))
if len(sys.argv) > 4:
    with open(sys.argv[4], "w") as out:
        out.write("package\tproduct\tread\tfile\n")
        for (package, _), products in sorted(found.items()):
            for product, reads in sorted(products.items()):
                for path, kind in sorted(reads):
                    out.write("%s\t%s\t%s\t%s\n" % (package, product, kind, path))
