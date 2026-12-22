"""go/internal/apple/generate's unit key as files come, go and change names in the folders its tests list (#fq27pz9).

Run from the root of the job's own copy of the tree. Each case is a commit there, never pushed, over the same start.
A scaffold kit, never landed.
"""
import json
import os
import subprocess
import sys

PACKAGE = "github.com/system-inc/adamic/go/internal/apple/generate"
HERE = "go/internal/apple/generate/testdata/"
BINARY = os.path.join(os.environ["TMPDIR"], "unit_keys")


def git(*arguments):
    done = subprocess.run(["git", "-c", "user.name=kit", "-c", "user.email=kit@loom.invalid", "-c",
                           "commit.gpgsign=false", *arguments], capture_output=True, text=True)
    if done.returncode:
        sys.exit("git %s: %s" % (" ".join(arguments), done.stderr))
    return done.stdout.strip()


def keyed():
    done = subprocess.run([BINARY, "-floor", "none"], capture_output=True, text=True)
    if done.returncode:
        sys.exit("unit_keys: " + done.stderr[-2000:])
    lines = [json.loads(line) for line in done.stdout.splitlines()]
    keys = {line["package"]: line for line in lines if "package" in line}
    mine = keys[PACKAGE]
    if "key" not in mine or mine.get("wide"):
        sys.exit("the package has no narrow key, so a move would show nothing: %s" % json.dumps(mine)[:600])
    return keys


subprocess.run(["go", "build", "-o", BINARY, "./go/command/steward/unit_key/cmd/unit_keys"], check=True)
print("tree", git("rev-parse", "HEAD^{tree}"), "commit", git("rev-parse", "HEAD"))
declared = [line for line in open("go/command/steward/policy/executors.txt") if "go/internal/apple/generate" in line]
print("reads lines naming the package:", [line.strip() for line in declared])
alone = len(sys.argv) > 1 and sys.argv[1] == "alone"
if alone:
    # The package without the compilers its tests declare, whose own reads and closures its key holds too: what moves
    # its key here is its own files and closure alone.
    path = "go/command/steward/policy/compiler-dependencies.json"
    held = json.load(open(path))
    print("compilers taken out of the package's entry:", held["packages"].pop("go/internal/apple/generate"))
    with open(path, "w") as file:
        json.dump(held, file, indent=4)
    git("add", path)
    git("commit", "-q", "--no-verify", "-m", "kit: the package alone")
start = keyed()
print("the package", "alone" if alone else "as the tree keys it")
print("start key   ", start[PACKAGE]["key"])


def add(path):
    def change():
        with open(path, "w") as file:
            file.write("// a file the kit adds\n")
    return change


def remove(path):
    return lambda: git("rm", "-q", path)


def rename(path, to):
    return lambda: git("mv", path, to)


failed = 0
cases = [
    ("added to AppKit's Headers", add(HERE + "SDK/AppKit.framework/Headers/Added.h"), True),
    ("added to Foundation's Headers", add(HERE + "SDK/Foundation.framework/Headers/Added.h"), True),
    ("added to golden", add(HERE + "golden/added.txt"), True),
    ("added to golden/appkit, below a listed folder", add(HERE + "golden/appkit/added.d.ts"), True),
    ("removed from golden", remove(HERE + "golden/holds.txt"), True),
    ("renamed in Foundation's Headers, its bytes the same",
     rename(HERE + "SDK/Foundation.framework/Headers/Shapes.h", HERE + "SDK/Foundation.framework/Headers/Forms.h"), True),
    # The control: a commit that touches nothing of the package's, so a key that moved for any commit shows here.
    ("CONTROL, added beside go/tests/rulings", add("go/tests/rulings/added.txt"), False),
    ("CONTROL, added beside go/progress/meter_daily", add("go/progress/meter_daily/added.txt"), False),
]
origin = git("rev-parse", "HEAD")
for name, change, moves in cases:
    change()
    git("add", "-A", "go/internal", "go/tests", "go/progress")
    git("commit", "-q", "--no-verify", "-m", "kit: " + name)
    files = git("diff", "--name-status", "-M", origin, "HEAD")
    after = keyed()
    moved = after[PACKAGE]["key"] != start[PACKAGE]["key"]
    others = sorted(p for p in start if p != PACKAGE and after[p].get("key") != start[p].get("key"))
    good = moved == moves
    failed += not good
    print("%s %s [%s]\n  before %s\n  after  %s\n  %s; %d other packages' keys moved: %s" % (
        "PASS" if good else "FAIL", name, files.replace("\t", " ").replace("\n", "; "), start[PACKAGE]["key"],
        after[PACKAGE]["key"], "moved" if moved else "the same", len(others),
        ", ".join(p.split("adamic/", 1)[1] for p in others[:6])))
    # Back to the start in the job's own copy, by a commit that undoes the case.
    git("revert", "--no-edit", "HEAD")
    if git("rev-parse", "HEAD^{tree}") != git("rev-parse", origin + "^{tree}"):
        sys.exit("the case didn't undo whole")
again = keyed()[PACKAGE]["key"]
print("%s undone whole, the start's key is back: %s" % ("PASS" if again == start[PACKAGE]["key"] else "FAIL", again))
failed += again != start[PACKAGE]["key"]
print("KIT FAIL" if failed else "KIT PASS")
sys.exit(1 if failed else 0)
