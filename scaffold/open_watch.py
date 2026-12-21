# open_watch.py <root> <out> <stop>: watches every directory of the tree at <root> (outside .git and libraries/) with
# inotify and writes <out>, each open of a file under <root> as the time it was read off the queue and the path,
# repository-relative, once <stop> exists. inotify slows
# no process it watches, where strace stopped the settle's every traced call. A scaffold for task #0g4eykb, never
# landed.
import ctypes
import os
import select
import struct
import sys
import time

root, out, stop = sys.argv[1].rstrip("/"), sys.argv[2], sys.argv[3]
libc = ctypes.CDLL(None, use_errno=True)
IN_OPEN, IN_CREATE, IN_MOVED_TO, IN_ISDIR, IN_Q_OVERFLOW = 0x20, 0x100, 0x80, 0x40000000, 0x4000
descriptor = libc.inotify_init1(os.O_NONBLOCK)
if descriptor < 0:
    sys.exit(f"inotify_init1: errno {ctypes.get_errno()}")
watched = {}


def watch(directory):
    handle = libc.inotify_add_watch(descriptor, directory.encode(), IN_OPEN | IN_CREATE | IN_MOVED_TO)
    if handle < 0:
        print(f"open_watch: can't watch {directory}: errno {ctypes.get_errno()}", file=sys.stderr)
        return
    watched[handle] = directory


for directory, children, _ in os.walk(root):
    relative = os.path.relpath(directory, root)
    if relative == "." :
        children[:] = [child for child in children if child not in (".git", "libraries")]
    watch(directory)
print(f"open_watch: {len(watched)} directories", file=sys.stderr, flush=True)
opened = []
overflowed = 0
header = struct.Struct("iIII")
while True:
    ready, _, _ = select.select([descriptor], [], [], 1.0)
    if not ready:
        if os.path.exists(stop):
            break
        continue
    try:
        data = os.read(descriptor, 1 << 20)
    except BlockingIOError:
        continue
    offset = 0
    now = time.time()
    while offset < len(data):
        handle, mask, _, length = header.unpack_from(data, offset)
        name = data[offset + header.size: offset + header.size + length].rstrip(b"\0").decode(errors="replace")
        offset += header.size + length
        if mask & IN_Q_OVERFLOW:
            overflowed += 1
            continue
        directory = watched.get(handle)
        if directory is None:
            continue
        path = os.path.join(directory, name) if name else directory
        if mask & IN_ISDIR:
            if mask & (IN_CREATE | IN_MOVED_TO):
                watch(path)
            continue
        if mask & IN_OPEN:
            opened.append((now, os.path.relpath(path, root)))
with open(out, "w") as written:
    for when, path in opened:
        written.write(f"{when:.6f} {path}\n")
print(f"open_watch: {len(opened)} files opened, {overflowed} queue overflows", file=sys.stderr, flush=True)
