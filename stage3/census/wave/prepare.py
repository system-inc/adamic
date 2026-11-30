"""Lay a wave probe without updating the source repository."""
import hashlib
from itertools import pairwise
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

from patches import with_ancestors

SCRIPTS = ("wave.sh", "wave.py", "run.sh", "tables.py", "patches.py")


def git(*args, **kwargs):
    return subprocess.check_output(("git", *args), **kwargs)


def revision(name):
    return git("rev-parse", "--verify", "--end-of-options", name + "^{commit}").decode().strip()


def is_ancestor(older, newer):
    command = ("git", "merge-base", "--is-ancestor", older, newer)
    status = subprocess.run(command).returncode
    if status > 1 or status < 0:
        raise subprocess.CalledProcessError(status, command)
    return status == 0


def patch_origins(names, revisions):
    """Find the latest comparable ancestor for each head, before laying patches."""
    ancestors = [set() for _ in revisions]
    for earlier, sha in enumerate(revisions):
        for later in range(earlier + 1, len(revisions)):
            if revisions[later] == sha:
                raise ValueError(f"repeated head: {names[later]} is the same commit as {names[earlier]} ({sha})")
            if is_ancestor(revisions[later], sha):
                raise ValueError(f"out of order: {names[later]} is below {names[earlier]} but listed after it")
            if is_ancestor(sha, revisions[later]):
                ancestors[later].add(earlier)

    parents = []
    for number, prior in enumerate(ancestors):
        ordered = sorted(prior)
        for older, newer in pairwise(ordered):
            if older not in ancestors[newer]:
                raise ValueError(f"{names[number]} has incomparable earlier ancestors: "
                                 f"{names[older]} and {names[newer]}")
        parents.append(ordered[-1] if ordered else None)
    return parents


def prepare(out, base, names):
    root = Path(os.fsdecode(git("rev-parse", "--show-toplevel").rstrip())).resolve()
    worktrees = git("worktree", "list", "--porcelain", "-z").split(b"\0")
    roots = [Path(os.fsdecode(row[len(b"worktree "):])).resolve()
             for row in worktrees if row.startswith(b"worktree ")]
    common = Path(os.fsdecode(git("rev-parse", "--path-format=absolute", "--git-common-dir").rstrip())).resolve()
    if out.exists() or any(out.is_relative_to(path) for path in [root, common, *roots]):
        raise ValueError(f"output must be a new directory outside the repository's worktrees: {out}")
    os.chdir(root)
    base = revision(base)
    main = revision("refs/remotes/origin/main")
    revisions = [revision(name) for name in names]
    parents = patch_origins(names, revisions)
    objects = git("rev-parse", "--path-format=absolute", "--git-path", "objects").decode().strip()
    manifest = {"base": base, "main": main, "heads": []}
    with tempfile.TemporaryDirectory(prefix=".wave-", dir=out.parent) as temporary:
        scratch = Path(temporary)
        private_objects = scratch / "objects"
        private_objects.mkdir()
        env = dict(os.environ, GIT_INDEX_FILE=str(scratch / "index"),
                   GIT_OBJECT_DIRECTORY=str(private_objects),
                   GIT_ALTERNATE_OBJECT_DIRECTORIES=objects)
        probe = scratch / "probe"
        probe.mkdir()

        def reset_index():
            git("read-tree", "--reset", base, env=env)

        def apply(patch):
            return subprocess.run(("git", "-c", "apply.ignoreWhitespace=no", "apply", "--cached",
                                   "--allow-empty", "--whitespace=nowarn", str(patch)),
                                  env=env, capture_output=True, text=True)

        reset_index()
        for number, (name, sha, parent) in enumerate(zip(names, revisions, parents), 1):
            merge_base = git("merge-base", main, sha).decode().strip()
            if parent is not None:
                ancestor = revisions[parent]
                if is_ancestor(ancestor, merge_base):
                    parent = None
                elif not is_ancestor(merge_base, ancestor):
                    raise ValueError(f"{name} has unrelated patch bases: earlier head "
                                     f"{names[parent]} ({ancestor}) and main merge base {merge_base}")
            laid_from = revisions[parent] if parent is not None else merge_base
            laid_from_head = parent + 1 if parent is not None else None
            label = re.sub(r"[^A-Za-z0-9._-]", "-", name)[:100]
            patch = probe / f"{number:02d}-{label}.patch"
            diff = ("diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-relative")
            content = git(*diff, "--binary", "--full-index", "--src-prefix=a/", "--dst-prefix=b/",
                          laid_from, sha, "--")
            patch.write_bytes(content)
            result = apply(patch)
            if result.returncode:
                prior = manifest["heads"]
                chain = with_ancestors(prior, (laid_from_head,))
                conflicts = []
                for earlier in [None, *(i for i in range(1, number) if i not in chain)]:
                    reset_index()
                    prerequisites = with_ancestors(prior, (laid_from_head, earlier))
                    if any(apply(probe / prior[i - 1]["patch"]).returncode for i in prerequisites):
                        continue
                    if apply(patch).returncode:
                        conflicts.append(prior[earlier - 1]["name"] if earlier is not None else base)
                against = ", ".join(conflicts or [head["name"] for head in prior])
                raise ValueError(f"{name} does not stack with {against}: {result.stderr.strip()}")
            paths = git(*diff, "--name-only", "-z", laid_from, sha, "--").split(b"\0")
            manifest["heads"].append({"name": name, "sha": sha, "merge_base": merge_base,
                                      "laid_from": laid_from, "laid_from_head": laid_from_head,
                                      "patch": patch.name, "sha256": hashlib.sha256(content).hexdigest(),
                                      "paths": [os.fsdecode(path) for path in paths if path]})
        (probe / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
        for script in SCRIPTS:
            shutil.copy2(Path(__file__).with_name(script), probe)
        comparator = Path(__file__).resolve().parents[3] / "cloud/gates/units-compare.py"
        shutil.copy2(comparator, probe)
        probe.rename(out)


if __name__ == "__main__":
    if len(sys.argv) < 4:
        sys.exit(f"usage: {sys.argv[0]} <out-dir> <base-sha> <head>...")
    try:
        prepare(Path(sys.argv[1]).resolve(), sys.argv[2], sys.argv[3:])
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"FAIL prepare: {error}")
