#!/usr/bin/env python3
"""manifest.py: the admission-delta corpora at one sha, as the JSON manifest go/command/adamic_admission_delta reads with
--manifest (@system_adamic's ruling, Oct 9 07:20; #9dse25n, @system_adamic_tests). Each corpus is a list of program
paths pinned by git blob hash at the sha, read from git, never from the working tree, so the manifest is the sha's own.

	go/tests/admission/manifest.py [--sha <sha>] [--repository <path>] > manifest.json

The corpora, in the order a deterministic sample draws them:
- witnesses: small programs the test audit found that separate a miscompile from a correct build (their README says
  which), go/tests/admission/witnesses/; the cheapest and sharpest, so the tool should never sample them away.
- fixtures: the oracle's programs at every depth, the loader's 0.1 compile programs, the flow, lowering and
  conformance programs, excluding runtime-only negative pins under oracle/testdata/bind_runtime.
- review: the reviewers' programs review/ kept until it left on Dec 10, now under go/tests/admission/review/,
  with the loom-implied-target products and map-shape.a under go/compiler/lower/testdata/.
- fuzz: the fuzzer's kept programs, once it writes them to the tree (#s2n8gc6); empty until then, and said so.
- stage3: the stage 3 programs at every depth, under adamic/language/, go/tests/typescript/, go/tests/admission/
  (but its review and witness programs), go/progress/ and tools/typescript/. It leaves out the tsc driver's corpus
  (go/progress/drivers/tsc/corpus), the test inputs the driver feeds to a compiled tsc as data, which are tsc's
  programs, not Adamic's.

Every corpus collects `.ts` beside `.a` (#nc3k59z): a fixture moved to its `.ts` twin stays in the corpus, so a delta
of 0 means nothing was newly refused, never that the programs left. A `**` segment matches any number of
directories, so a nested directory is never silently outside its corpus. Includes and excludes read through the one
matcher, so a pattern means the same on either side. Each corpus names its programs in both layouts, before the
layout move (#bbx919d) and after it, so the delta reads the same corpora at a base before the move as at a head
after it; a layout's patterns match nothing in the other.
"""
import argparse
import json
import re
import subprocess
import sys

corpora = [
    ("witnesses", ["go/tests/admission/witnesses/*.a", "go/tests/admission/witnesses/*.ts",
                   "review/admission-corpus/witnesses/*.a", "review/admission-corpus/witnesses/*.ts"], []),
    ("fixtures", ["go/tests/oracle/testdata/**/*.a", "go/tests/oracle/testdata/**/*.ts", "go/compiler/load/testdata/0.1/compile/*.ts", "go/compiler/load/testdata/0.1/compile/*/main.ts", "go/internal/flow/testdata/**/*.a", "go/internal/flow/testdata/**/*.ts", "go/compiler/lower/testdata/**/*.a", "go/compiler/lower/testdata/**/*.ts", "go/internal/conformance/testdata/**/*.a", "go/internal/conformance/testdata/**/*.ts",
                  "internal/oracle/testdata/**/*.a", "internal/oracle/testdata/**/*.ts", "compiler/load/testdata/0.1/compile/*.ts",
                  "compiler/load/testdata/0.1/compile/*/main.ts", "internal/flow/testdata/**/*.a", "internal/flow/testdata/**/*.ts",
                  "compiler/lower/testdata/**/*.a", "compiler/lower/testdata/**/*.ts", "internal/conformance/testdata/**/*.a",
                  "internal/conformance/testdata/**/*.ts"],
     ["go/tests/oracle/testdata/bind_runtime/**/*", "internal/oracle/testdata/bind_runtime/**/*",
      "go/compiler/lower/testdata/loom-implied-target/**/*", "go/compiler/lower/testdata/map-shape.a"]),
    ("review", ["go/tests/admission/review/*/*.a", "go/tests/admission/review/*/*.ts", "go/tests/admission/review/*/*/*.a",
                "go/tests/admission/review/*/*/*.ts", "go/compiler/lower/testdata/loom-implied-target/*.a",
                "go/compiler/lower/testdata/map-shape.a",
                "review/*/*.a", "review/*/*.ts", "review/*/*/*.a", "review/*/*/*.ts"],
     ["review/test-audit/**/*", "review/admission-corpus/**/*"]),
    ("fuzz", ["go/internal/fuzz/corpus/*.a", "go/internal/fuzz/corpus/*.ts"], []),
    ("stage3", ["adamic/language/**/*.a", "adamic/language/**/*.ts", "go/tests/typescript/**/*.a",
                "go/tests/typescript/**/*.ts", "go/tests/admission/**/*.a", "go/tests/admission/**/*.ts", "go/progress/**/*.a",
                "go/progress/**/*.ts", "tools/typescript/**/*.a", "tools/typescript/**/*.ts",
                "stage3/**/*.a", "stage3/**/*.ts", "tests/**/*.a", "tests/**/*.ts", "measure/typescript/**/*.a",
                "measure/typescript/**/*.ts"],
     ["go/progress/drivers/tsc/corpus/**/*", "go/tests/admission/review/**/*", "go/tests/admission/witnesses/**/*",
      "measure/typescript/drivers/tsc/corpus/**/*"]),
]


def segments(pattern):
    # A pattern as a regular expression: * and ? stay inside one segment, and a `**/` segment matches zero or more
    # directories.
    expression = ""
    for part in re.split(r"(\*\*/|\*|\?)", pattern):
        if part == "**/":
            expression += "(?:[^/]+/)*"
        elif part == "*":
            expression += "[^/]*"
        elif part == "?":
            expression += "[^/]"
        else:
            expression += re.escape(part)
    return re.compile(expression + r"\Z")


def matches(path, patterns):
    return any(segments(pattern).match(path) for pattern in patterns)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--sha", default="HEAD")
    parser.add_argument("--repository", default=".")
    arguments = parser.parse_args()
    sha = subprocess.run(["git", "-C", arguments.repository, "rev-parse", arguments.sha], check=True, capture_output=True, text=True).stdout.strip()
    listing = subprocess.run(["git", "-C", arguments.repository, "ls-tree", "-r", "--full-tree", sha], check=True, capture_output=True, text=True).stdout
    blobs = {}
    for line in listing.splitlines():
        meta, path = line.split("\t", 1)
        mode, kind, blob = meta.split()
        if kind == "blob":
            blobs[path] = blob
    manifest = {"sha": sha, "generator": "go/tests/admission/manifest.py", "corpora": []}
    for name, include, exclude in corpora:
        programs = [{"path": path, "blob": blobs[path]} for path in sorted(blobs) if matches(path, include) and not matches(path, exclude)]
        manifest["corpora"].append({"name": name, "patterns": include, "programs": programs})
    json.dump(manifest, sys.stdout, indent=1)
    sys.stdout.write("\n")
    print(" ".join("%s=%d" % (corpus["name"], len(corpus["programs"])) for corpus in manifest["corpora"]), file=sys.stderr)


if __name__ == "__main__":
    main()
