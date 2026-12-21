# trace_filter.py <root> <out>: reads strace -f -y output on stdin and writes <out>, one line a path under <root>,
# repository-relative, with the programs (execve basenames) whose processes opened or stat'ed it. A scaffold for task
# #0g4eykb's traced run, never landed.
import os
import re
import sys

root, out = sys.argv[1].rstrip("/") + "/", sys.argv[2]
exe = {}
seen = {}
call = re.compile(r"^(\d+)\s+(?:<\.\.\. )?(\w+)\(?(.*)$")
quoted = re.compile(r'"((?:[^"\\]|\\.)*)"')
cwd_of = re.compile(r"^\s*(?:AT_FDCWD|\d+)<([^>]*)>,")
returned = re.compile(r"=\s+\d+<([^>]*)>")


def note(pid, path):
    if not path.startswith(root):
        return
    relative = os.path.normpath(path[len(root):])
    if relative.startswith("..") or relative == ".":
        return
    seen.setdefault(relative, set()).add(exe.get(pid, "?"))


for line in sys.stdin:
    match = call.match(line)
    if not match:
        continue
    pid, name, rest = match.groups()
    if name == "execve":
        program = quoted.search(rest)
        if program and "= 0" in rest:
            exe[pid] = os.path.basename(program.group(1))
        continue
    if name in ("clone", "clone3", "fork", "vfork"):
        child = re.search(r"=\s+(\d+)", rest)
        if child:
            exe[child.group(1)] = exe.get(pid, "?")
        continue
    resolved = returned.search(rest)
    if resolved:
        note(pid, resolved.group(1))
        continue
    path = quoted.search(rest)
    if not path:
        continue
    text = path.group(1)
    if text.startswith("/"):
        note(pid, os.path.normpath(text))
        continue
    cwd = cwd_of.search(rest)
    if cwd:
        note(pid, os.path.normpath(os.path.join(cwd.group(1), text)))

with open(out, "w") as written:
    for relative in sorted(seen):
        written.write(relative + "\t" + ",".join(sorted(seen[relative])) + "\n")
