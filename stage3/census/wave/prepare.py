"""Lay a wave probe without updating the source repository."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

SCRIPTS = ("wave.sh", "wave.py", "run.sh", "tables.py")


def git(*args, **kwargs):
    return subprocess.check_output(("git", *args), **kwargs)


def revision(name):
    return git("rev-parse", "--verify", "--end-of-options", name + "^{commit}").decode().strip()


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
        for number, name in enumerate(names, 1):
            sha = revision(name)
            merge_base = git("merge-base", main, sha).decode().strip()
            label = re.sub(r"[^A-Za-z0-9._-]", "-", name)[:100]
            patch = probe / f"{number:02d}-{label}.patch"
            diff = ("diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-relative")
            content = git(*diff, "--binary", "--full-index", "--src-prefix=a/", "--dst-prefix=b/",
                          merge_base, sha, "--")
            patch.write_bytes(content)
            result = apply(patch)
            if result.returncode:
                prior = manifest["heads"]
                conflicts = []
                for earlier in [None, *prior]:
                    reset_index()
                    if earlier and apply(probe / earlier["patch"]).returncode:
                        continue
                    if apply(patch).returncode:
                        conflicts.append(earlier["name"] if earlier else base)
                against = ", ".join(conflicts or [head["name"] for head in prior])
                raise ValueError(f"{name} does not stack with {against}: {result.stderr.strip()}")
            paths = git(*diff, "--name-only", "-z", merge_base, sha, "--").split(b"\0")
            manifest["heads"].append({"name": name, "sha": sha, "merge_base": merge_base,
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
