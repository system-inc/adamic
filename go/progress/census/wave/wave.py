"""Run the per-head kit over a verified ordered stack."""
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from contextlib import nullcontext
from hashlib import sha256
from itertools import count
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tempfile
from threading import Lock
from time import monotonic

from patches import with_ancestors
from tables import Reading, attribute, changed_units, pair_units, read_table, require_restricted, site_changes

PROBE = Path(__file__).resolve().parent
GIB = 1024 ** 3


def git(*args):
    return subprocess.check_output(("git", *args))


def verify():
    manifest = json.loads((PROBE / "manifest.json").read_text())
    base = manifest["base"]
    if not re.fullmatch(r"[a-f0-9]{40}", base) or not manifest["heads"]:
        raise ValueError("expected a pinned base and at least one head")
    head = git("rev-parse", "HEAD").decode().strip()
    if head != base:
        parent = git("rev-parse", "--verify", "HEAD^").decode().strip()
        if parent != base or git("diff", "--name-only", base, head, "--", ".", ":(exclude)probe"):
            raise ValueError(f"expected {base} at HEAD or at HEAD^ with only probe changes, got {head}")
    for index, item in enumerate(manifest["heads"], 1):
        patch = item["patch"]
        if not re.fullmatch(rf"{index:02d}-[A-Za-z0-9._-]+\.patch", patch):
            raise ValueError(f"invalid patch name: {patch}")
        path = PROBE / patch
        if sha256(path.read_bytes()).hexdigest() != item["sha256"]:
            raise ValueError(f"patch digest mismatch: {patch}")
        # Prepare emits no rename records. Cross-check the paths on which the
        # reuse decisions depend, including added and deleted paths.
        stat = git("apply", "--allow-empty", "--numstat", "-z", str(path))
        paths = {os.fsdecode(row.split(b"\t", 2)[2]) for row in stat.split(b"\0") if row}
        if paths != set(item["paths"]):
            raise ValueError(f"patch paths disagree with manifest: {patch}")
        if "libraries/cohere" in paths:
            raise ValueError(f"{item['name']} changes cohere; the box only lays one cohere pin")
    return manifest


def apply_input(path):
    return path.startswith("adamic/language/adapt/") or path in {
        "adamic/language/apply.py", "adamic/language/apply.sh", "adamic/language/caches.py", "adamic/language/source.json",
        "adamic/language/api/package.json", "adamic/language/api/package-lock.json", "adamic/language/api/node_modules.sha256",
    }


def build_dependencies(stream, source):
    """Read repository package directories from the same overlay used to build."""
    text = stream.read_text().strip()
    packages = {}
    decoder = json.JSONDecoder()
    offset = 0
    while offset < len(text):
        package, offset = decoder.raw_decode(text, offset)
        while offset < len(text) and text[offset].isspace():
            offset += 1
        directory = Path(package.get("Dir", "/"))
        if directory.is_relative_to(source):
            packages[directory.relative_to(source).as_posix()] = bool(package.get("EmbedPatterns"))
    if not packages:
        raise ValueError(f"no repository packages in {stream}")
    return packages


def build_input(path, packages):
    # Overlay generation has non-Go inputs, and uses the latent helper tools.
    if path.startswith("go/progress/census/latent/") or path in {
        "go.mod", "go.sum", "go.work", "go.work.sum", "go/progress/meter/entry_overlay.py", "go/progress/meter/entry.go.txt",
    }:
        return True
    file = PurePosixPath(path)
    return file.parent.as_posix() in packages or any(
        embeds and file.is_relative_to(directory) for directory, embeds in packages.items())


def verdict(changes, relocated=0):
    units = defaultdict(set)
    for _, label, unit, _, after in changes:
        units[label].add(unit)
        if label == "added" and after is not None:
            units["newly stopping"].add(unit)
    newly = len(units["newly stopping"])
    print(f"TOTALS newly-stopping={newly} cleared={len(units['cleared'])} moved={len(units['moved'])} relocated={relocated}")
    if newly:
        print(f"VERDICT newly-stopping {newly}")
        return 1
    print("VERDICT clean")
    return 0


def memory_bytes():
    with open("/proc/meminfo") as source:
        physical = next(int(line.split()[1]) * 1024 for line in source if line.startswith("MemTotal:"))
    for path in (Path("/sys/fs/cgroup/memory.max"), Path("/sys/fs/cgroup/memory/memory.limit_in_bytes")):
        if path.is_file():
            limit = path.read_text().strip()
            if limit.isdecimal():
                physical = min(physical, int(limit))
    return physical


def tail(path):
    with path.open("rb") as stream:
        stream.seek(max(0, path.stat().st_size - 16 * 1024))
        return "\n".join(stream.read().decode(errors="replace").splitlines()[-40:])


class Wave:
    def __init__(self, manifest, selected, root):
        self.manifest = manifest
        self.heads = manifest["heads"]
        self.selected = selected
        self.root = root
        self.repo = Path.cwd()
        self.serial = count()
        self.lock = Lock()
        self.artifacts = {}
        self.binaries = {}
        self.build_seeds = {}
        self.locks = {}
        self.archive = root / "base.tar"
        self.cohere = root / "libraries/cohere"
        self.store = root / "restricted"
        self.cpu = min(16, max(1, len(os.sched_getaffinity(0)) // 4))
        self.memory = memory_bytes()
        self.memory_per_pass = min(48, max(1, (self.memory // GIB - 16) // 2))
        self.patches = {i: PROBE / item["patch"] for i, item in enumerate(self.heads, 1)}

    def setup(self):
        subprocess.run(("git", "archive", "-o", self.archive, self.manifest["base"]), check=True)
        shutil.copytree(self.repo / "libraries/cohere", self.cohere, symlinks=True,
                        ignore=shutil.ignore_patterns(".git"))

    def environment(self, scratch, store):
        temporary = scratch / "tmp"
        temporary.mkdir(parents=True, exist_ok=True)
        env = dict(os.environ, TMPDIR=str(temporary), GOTMPDIR=str(temporary),
                   GOCACHE=str(store / "go-cache"), STAGE3_CACHE=str(store / "stage3-cache"),
                   STAGE3_PRODUCT_STORE=str(store / "products"),
                   ADAMIC_BUILD_CACHE_DIR=str(store / "adamic-products"),
                   GOMAXPROCS=str(self.cpu), GOMEMLIMIT=f"{self.memory_per_pass}GiB",
                   NODE_DISABLE_COMPILE_CACHE="1", PYTHONDONTWRITEBYTECODE="1")
        for key in ("ADAMIC_BUILD_CACHE_URL", "GOCACHEPROG"):
            env.pop(key, None)
        return env

    def step(self, label, scratch, store, *args, cwd=None):
        started = monotonic()
        log = scratch / (args[0] + ".log")
        with log.open("w") as output:
            result = subprocess.run(("bash", PROBE / "run.sh", *args), cwd=cwd,
                                    env=self.environment(scratch, store), stdout=output, stderr=subprocess.STDOUT)
        print(f"PHASE {label} {args[0]} wall_seconds={monotonic() - started:.1f} exit={result.returncode}",
              flush=True)
        if result.returncode:
            raise ValueError(f"{label} {args[0]} failed (exit {result.returncode}); {log}\n{tail(log)}")

    def source(self, directory, patches):
        directory.mkdir()
        subprocess.run(("tar", "-xf", self.archive, "-C", directory), check=True)
        for number in patches:
            result = subprocess.run(("git", "-c", "apply.ignoreWhitespace=no", "apply", "--allow-empty",
                                     "--whitespace=nowarn", str(self.patches[number])),
                                    cwd=directory, capture_output=True, text=True)
            if result.returncode:
                names = ", ".join(self.heads[i - 1]["name"] for i in patches)
                raise ValueError(f"cannot apply {self.heads[number - 1]['name']} in [{names}]: "
                                 f"{result.stderr.strip()}")
        (directory / "libraries/cohere").rmdir()
        (directory / "libraries/cohere").symlink_to(self.cohere, target_is_directory=True)
        (directory / "adamic/language/api/node_modules").symlink_to(self.repo / "adamic/language/api/node_modules",
                                                          target_is_directory=True)

    def input_patches(self, patches, predicate):
        return tuple(i for i in patches if any(predicate(p) for p in self.heads[i - 1]["paths"]))

    def build_patches(self, patches, dependencies):
        return self.input_patches(patches, lambda path: build_input(path, dependencies))

    def reusable_binary(self, patches):
        for binary, (built_with, dependencies) in self.binaries.items():
            if self.build_patches(built_with, dependencies) == self.build_patches(patches, dependencies):
                return binary
        return None

    def prepare(self, label, patches, independent=False):
        scratch = self.root / label
        scratch.mkdir()
        store = scratch if independent else self.store
        source = scratch / "source"
        tree = scratch / "adapted"
        binary = scratch / "census"
        apply_key = self.input_patches(patches, apply_input)
        # Seed dependencies group likely-identical builds for locking. The
        # actual artifact's own dependencies always decide whether it is reusable.
        with self.lock:
            apply_lock = self.locks.setdefault(("apply", apply_key), Lock())
            build_key = self.build_patches(patches, self.build_seeds)
            build_lock = self.locks.setdefault(("build", build_key), Lock())
        try:
            with apply_lock if not independent else nullcontext():
                cached = None if independent else self.artifacts.get(apply_key)
                if cached is None:
                    self.make("apply", label, patches, source, scratch, store, tree)
                    if not independent:
                        self.artifacts[apply_key] = tree
                else:
                    tree = cached
                    print(f"REUSED {label} apply from {tree.parent.name}", flush=True)
            with build_lock if not independent else nullcontext():
                with self.lock:
                    cached = None if independent else self.reusable_binary(patches)
                if cached is None:
                    self.make("build", label, patches, source, scratch, store, binary)
                    dependencies = build_dependencies(scratch / "census-deps.json", source)
                    with self.lock:
                        self.binaries[binary] = patches, dependencies
                        if independent:
                            for pkg, embeds in dependencies.items():
                                self.build_seeds[pkg] = embeds or self.build_seeds.get(pkg, False)
                else:
                    binary = cached
                    print(f"REUSED {label} build from {binary.parent.name}", flush=True)
        finally:
            if source.exists():
                shutil.rmtree(source)
        return tree, binary

    def make(self, phase, label, patches, source, scratch, store, path):
        if not source.exists():
            started = monotonic()
            self.source(source, patches)
            print(f"PHASE {label} lay wall_seconds={monotonic() - started:.1f}", flush=True)
        if phase == "apply":
            self.step(label, scratch, store, phase, path, cwd=source)
        else:
            self.step(label, scratch, store, phase, self.selected, scratch, cwd=source)

    def measure(self, label, products, file=None):
        tree, binary = products
        if file:
            path = PurePosixPath(file)
            if path.is_absolute() or ".." in path.parts or "\n" in file:
                raise ValueError(f"invalid census file path {file!r}")
            # A deleted source is an empty table. Attribute distinguishes an
            # absent unit from a measured clear.
            if not (tree / file).is_file():
                print(f"ABSENT {label} {file}", flush=True)
                return Reading("full", {}, sources={file: tree / file}), 0
        scratch = self.root / f"stream-{next(self.serial):04d}"
        scratch.mkdir()
        prefix = scratch / self.selected
        store = self.store if file else self.root / label
        try:
            self.step(label + (f" {file}" if file else ""), scratch, store,
                      "pass", self.selected, binary, tree, prefix, file or "")
        finally:
            rss = prefix.with_suffix(".rss")
            if rss.exists():
                print(f"RSS {label} {file or 'whole'} {rss.read_text().strip()}", flush=True)
        peak = int(rss.read_text().strip().split("=")[-1]) * 1024
        return read_table(prefix.with_suffix(".jsonl"), tree, self.selected, file), peak

    def whole(self, label, patches):
        products = self.prepare(label, patches, independent=True)
        table, peak = self.measure(label, products)
        return products, table, peak

    def restricted(self, pool, jobs, seed):
        results = {label: Reading("full", {}) for label, _, _ in jobs}
        passes = []
        preparations = {}

        def submit_files(label, products, files):
            for file in sorted(files):
                passes.append((label, pool.submit(self.measure, label, products, file)))

        for label, patches, files in jobs:
            if label in seed:
                submit_files(label, seed[label], files)
            else:
                preparations[pool.submit(self.prepare, label, patches)] = (label, files)
        for preparation in as_completed(preparations):
            label, files = preparations[preparation]
            submit_files(label, preparation.result(), files)
        for label, future in passes:
            table, _ = future.result()
            results[label].stops.update(require_restricted(table, label))
            results[label].sources.update(table.sources)
        return results

    def run(self):
        started = monotonic()
        self.setup()
        print(f"PHASE shared-archive wall_seconds={monotonic() - started:.1f}", flush=True)
        patches = tuple(self.patches)
        started = monotonic()
        with ThreadPoolExecutor(max_workers=2) as pool:
            base_job = pool.submit(self.whole, "base", ())
            stack_job = pool.submit(self.whole, "stack", patches)
            base_products, whole_base, base_peak = base_job.result()
            stack_products, whole_stack, stack_peak = stack_job.result()
        print(f"PHASE whole wall_seconds={monotonic() - started:.1f}", flush=True)
        for group, products in (((), base_products), (patches, stack_products)):
            self.artifacts.setdefault(self.input_patches(group, apply_input), products[0])

        # The verdict judges stops in bodies. A scoped pass's stops are said beside it, and named in the SITE lines.
        for label, reading in (("base", whole_base), ("stack", whole_stack)):
            print(f"TAIL {label} units={sum(reading.tail.values())} {json.dumps(reading.tail)}", flush=True)

        base, stack = whole_base.stops, whole_stack.stops
        units = changed_units(base, stack)
        files = {unit[0] for unit in units}
        # Reserve 16 GiB for the job and at least 24 GiB per restricted
        # worker, or twice the larger observed whole peak if that's higher.
        allowance = max(24 * GIB, 2 * max(base_peak, stack_peak))
        available = max(GIB, self.memory - 16 * GIB)
        workers = min(4, max(1, available // allowance))
        self.memory_per_pass = max(1, min(allowance, available // workers) // GIB)
        print(f"RESTRICTED workers={workers} slot_bytes={allowance} files={len(files)} units={len(units)}",
              flush=True)
        prefixes = [(f"prefix-{i:02d}", patches[:i], files) for i in range(1, len(patches))] if units else []
        started = monotonic()
        with ThreadPoolExecutor(max_workers=workers) as pool:
            jobs = [("base", (), files), ("stack", patches, files), *prefixes]
            probes = self.restricted(pool, jobs, {"base": base_products, "stack": stack_products})
            changes = attribute(base, stack, [probes[label] for label, _, _ in prefixes],
                                probes["base"], probes["stack"])
            print(f"PHASE attribution wall_seconds={monotonic() - started:.1f} prefixes_probed={len(prefixes)}",
                  flush=True)
            pairs = pair_units(base, stack, changes)
            started = monotonic()
            pair_jobs = [(f"pair-{a:02d}-{b:02d}", with_ancestors(self.heads, (a, b)),
                          {unit[0] for unit in pairs[a, b]})
                         for a, b in sorted(pairs)]
            pair_tables = self.restricted(pool, pair_jobs, {})
            print(f"PHASE pairs wall_seconds={monotonic() - started:.1f} pairs_probed={len(pair_jobs)}", flush=True)
        for unit in sorted(units):
            print("UNIT", json.dumps({"unit": unit, "base": base.get(unit), "stack": stack.get(unit),
                                      "base_present": unit in base, "stack_present": unit in stack}))
        for number, head in enumerate(self.heads, 1):
            print("HEAD", json.dumps({"number": number, **head}))
            for index, label, unit, before, after in changes:
                if index == number and label not in {"added", "removed"}:
                    print("CHANGE", json.dumps({"change": label, "unit": unit, "before": before, "after": after}))
        for index, label, unit, _, after in changes:
            if label == "added":
                stop = "none" if after is None else json.dumps(after)
                print(f"ADDED {json.dumps(unit)} at {self.heads[index - 1]['name']} first stop {stop}")
        for index, label, unit, _, _ in changes:
            if label == "removed":
                print(f"REMOVED {json.dumps(unit)} at {self.heads[index - 1]['name']}")
        for (label, laid, _), pair in zip(pair_jobs, sorted(pairs), strict=True):
            table = pair_tables[label].stops
            for unit in sorted(pairs[pair]):
                print("PAIR", json.dumps({"heads": [self.heads[i - 1]["name"] for i in pair], "unit": unit,
                                         "laid_heads": [self.heads[i - 1]["name"] for i in laid],
                                         "base": base.get(unit), "base_present": unit in base, "pair": table.get(unit),
                                         "present": unit in table}))
        relocated = 0
        for label, unit, site in site_changes(whole_base, whole_stack):
            if label == "relocated":
                before, after = site
                record = {"before": before, "after": after}
                relocated += 1
            else:
                record = {"site": site}
            print("SITE", json.dumps({"change": label, "unit": unit, **record}))
        return changes, relocated


def main():
    manifest = verify()
    if sys.argv[1] == "--verify":
        return
    directory = Path(os.environ.get("LOOM_JOB_SCRATCH") or tempfile.gettempdir()).resolve()
    root = Path(tempfile.mkdtemp(prefix="wave-", dir=directory))
    print(f"WAVE base={manifest['base']} pass={sys.argv[1]} scratch={root}", flush=True)
    started = monotonic()
    try:
        result = Wave(manifest, sys.argv[1], root).run()
    finally:
        print(f"PHASE total wall_seconds={monotonic() - started:.1f}", flush=True)
    return verdict(*result)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"FAIL wave: {error}")
