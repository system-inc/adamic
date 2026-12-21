# trace_attribute.py <root> <out>: reads `strace -f -y -s 400` output on stdin and writes <out>, one line a path under
# <root> with each program that opened or stat'ed it, a program being its executable and first arguments. A scaffold
# for task #0g4eykb, never landed.
import os
import re
import sys

root, out = sys.argv[1].rstrip("/") + "/", sys.argv[2]
program = {}
pending = {}
seen = {}
line_of = re.compile(r"^(\d+)\s+(.*)$")
string = re.compile(r'"((?:[^"\\]|\\.)*)"')
cwd_of = re.compile(r"^\s*(?:AT_FDCWD|\d+)<([^>]*)>,")
returned = re.compile(r"=\s+\d+<([^>]*)>")


def describe(rest):
    path = string.search(rest)
    argv = re.search(r"\[(.*?)\]", rest)
    words = string.findall(argv.group(1)) if argv else []
    name = os.path.basename(path.group(1)) if path else "?"
    shown = [word for word in words[1:6]]
    return " ".join([name] + shown)[:240]


def note(pid, path, kind):
    if not path.startswith(root):
        return
    relative = os.path.normpath(path[len(root):])
    if relative.startswith("..") or relative == ".":
        return
    seen.setdefault(relative, set()).add(kind + " " + program.get(pid, "?"))


for text in sys.stdin:
    match = line_of.match(text)
    if not match:
        continue
    pid, rest = match.groups()
    if rest.startswith("execve("):
        pending[pid] = describe(rest[len("execve("):])
        if re.search(r"\)\s+=\s+0\s*$", rest):
            program[pid] = pending.pop(pid)
        continue
    if rest.startswith("<... execve resumed>"):
        if re.search(r"=\s+0\s*$", rest) and pid in pending:
            program[pid] = pending.pop(pid)
        else:
            pending.pop(pid, None)
        continue
    clone = re.match(r"(?:<\.\.\. )?(clone3?|fork|vfork)\b", rest)
    if clone:
        child = re.search(r"=\s+(\d+)\s*$", rest)
        if child:
            program[child.group(1)] = program.get(pid, "?")
        continue
    call = re.match(r"(?:<\.\.\. )?(\w+)(?: resumed>)?\(?(.*)$", rest)
    body = call.group(2) if call else rest
    kind = "open" if call and "open" in call.group(1) else "stat"
    resolved = returned.search(rest)
    if resolved:
        note(pid, resolved.group(1), kind)
        continue
    quoted = string.search(body)
    if not quoted:
        continue
    named = quoted.group(1)
    if named.startswith("/"):
        note(pid, os.path.normpath(named), kind)
        continue
    cwd = cwd_of.search(body)
    if cwd:
        note(pid, os.path.normpath(os.path.join(cwd.group(1), named)), kind)

with open(out, "w") as written:
    for relative in sorted(seen):
        written.write(relative + "\t" + " | ".join(sorted(seen[relative])) + "\n")
