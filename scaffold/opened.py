"""opened.py <strace> <root>: the files steward itself opened that lie under a listed folder and neverJudge leaves out,
by their paths in the tree, each kind counted, and every one but a test's named. A path in the copied tree counts as the tree's."""
import collections, json, re, subprocess, sys
trace, root = sys.argv[1], sys.argv[2]
tracked = set(subprocess.run(["git", "-C", root, "ls-files", "-z"], capture_output=True, text=True, check=True).stdout.split("\0"))
text = "\n".join(l for l in open(root + "/steward/Verify.jsonc").read().split("\n") if not l.strip().startswith("//"))
listed = json.loads(re.sub(r",(\s*[\]}])", r"\1", text)); never = listed["neverJudge"]
folders = [p for p in listed["wholeRunPaths"] if p.endswith("/")]
def left_out(p):
    parts = p.split("/")
    return any(p.startswith(f) for f in folders) and (p in never["files"] or parts[-1].endswith(tuple(never["endings"])) or any(f in parts[:-1] for f in never["folders"]))
lines = opened = 0; found = collections.Counter(); ours = set()
for line in open(trace, errors="replace"):
    lines += 1
    m = re.search(r'open(?:at)?\((?:AT_FDCWD|\d+), "([^"]+)"(.*)', line)
    if not m or " ENOENT " in line: continue
    opened += 1; path = m[1]
    parts = path.strip("/").split("/")
    for i in range(len(parts)):
        p = "/".join(parts[i:])
        if p in tracked and (not path.startswith("/") or path.startswith((root, "/run/")) ):
            ours.add(p)
            if left_out(p): found[p] += 1
            break
tests = {p for p in found if p.endswith("_test.go") and "/testdata/" not in p}
print(f"TRACED {lines} lines, {opened} opens, {len(ours)} tracked files opened by steward itself, {len(found)} of them left out, {len(tests)} of those tests")
for p in sorted(set(found) - tests): print("LEFT OUT AND OPENED", found[p], p)
listed_opened = [p for p in ours if any(p.startswith(f) for f in folders) and p not in found]
print("listed, held and opened:", len(listed_opened), sorted(p for p in listed_opened if not p.endswith(".go")))
sys.exit(0 if opened > 1000 and len(ours) > 100 else 1)
