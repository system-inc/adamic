"""Run each test of a package alone and say which of the given paths it, or a process it started, opened or read. The
kernel's inotify gives an open (IN_OPEN) and a read (IN_ACCESS) apart, and a read of a folder is a read of its names,
so a folder only opened is told from one listed. A scaffold, never landed."""
import ctypes, os, struct, subprocess, sys

OPEN, ACCESS, DIRECTORY = 0x20, 0x1, 0x40000000
libc = ctypes.CDLL(None, use_errno=True)
package, paths = sys.argv[1], [line for line in sys.argv[2].split(',') if line]
root = os.getcwd()
descriptor = libc.inotify_init1(os.O_NONBLOCK)
watches = {}
for path in paths:
    watch = libc.inotify_add_watch(descriptor, os.path.join(root, path).encode(), OPEN | ACCESS)
    if watch < 0:
        sys.exit(f'FAIL no watch on {path}: {os.strerror(ctypes.get_errno())}')
    watches[watch] = path


def drained():
    """What was reached since the last call: each path to how, a folder's own events alone, never a child's."""
    seen = {}
    while True:
        try:
            data = os.read(descriptor, 1 << 20)
        except BlockingIOError:
            return seen
        at = 0
        while at < len(data):
            watch, mask, _, length = struct.unpack_from('iIII', data, at)
            at += 16 + length
            if mask & 0x4000:
                sys.exit('FAIL the queue overflowed')
            path = watches.get(watch)
            if path is None or os.path.isdir(os.path.join(root, path)) and length:
                continue
            seen.setdefault(path, set()).add('read' if mask & ACCESS else 'opened')


# The control: a listing of a watched folder is a read, and an open of it alone isn't.
for path in paths:
    if os.path.isdir(os.path.join(root, path)):
        os.close(os.open(os.path.join(root, path), os.O_RDONLY | os.O_DIRECTORY))
        only = drained().get(path)
        os.listdir(os.path.join(root, path))
        both = drained().get(path)
        assert only == {'opened'} and both == {'opened', 'read'}, (path, only, both)
        print('CONTROL', path, 'an open is', sorted(only), 'and a listing', sorted(both))
        break
binary = os.path.join(os.environ['TMPDIR'], 'watched.test')
subprocess.run(['go', 'test', '-c', '-o', binary, './' + package], check=True)
folder = os.path.join(root, package)
names = [name for name in subprocess.check_output([binary, '-test.list', '.'], cwd=folder, text=True).split()
         if name.startswith('Test') and not name.startswith('TestProduct_')]
drained()
failed = 0
for name in names:
    result = subprocess.run([binary, '-test.run', '^' + name + '$', '-test.count=1', '-test.timeout=10m'], cwd=folder,
                            capture_output=True, text=True)
    seen = drained()
    failed += result.returncode != 0
    if seen:
        print('READS', package, name, '' if result.returncode == 0 else '(it failed)',
              ' '.join(f'{path}={"+".join(sorted(how))}' for path, how in sorted(seen.items())))
print(f'WATCHED {package}: {len(names)} tests, {failed} failed, {len(paths)} paths')
