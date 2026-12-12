"""Linux output edges. Node runs first; every assertion is against an observation of Node.
Python supplies POSIX child setup, PTYs and Linux's /proc, which Go's portable os/exec does not expose.
No wait here has a clock: the Go test runs this probe in a process group of its own under test_deadline, so a child
that never ends is killed with the group at the test's teardown, a red of the test's, never a timeout of ours. Every
child is reaped, including on assertion failures.
"""
import json
import os
import pty
import resource
import signal
import subprocess
import sys
import tempfile
import time

mode, commands = sys.argv[1], json.loads(sys.argv[2])
environment = dict(os.environ, ASAN_OPTIONS='detect_leaks=0')


def checked(node, other, label):
    assert (other.returncode, other.stdout, other.stderr) == (node.returncode, node.stdout, node.stderr), (
        label, 'Node', node.returncode, len(node.stdout), node.stderr[:200],
        'other', other.returncode, len(other.stdout), other.stderr[:200],
        'stdout prefixes', node.stdout[:100], other.stdout[:100])


# handler_installed reads whether the process has a handler of its own for sig: the signal's bit in SigCgt, the
# caught mask /proc/<pid>/status shows in hexadecimal.
def handler_installed(pid, sig):
    with open('/proc/%d/status' % pid) as status:
        for line in status:
            if line.startswith('SigCgt:'):
                return (int(line.split()[1], 16) >> (sig - 1)) & 1 == 1
    raise AssertionError(('no SigCgt line', pid))


# cpu_ticks is the CPU time the process has spent, user and system, in clock ticks: /proc/<pid>/stat's fields 14 and
# 15, counted after the command name's closing parenthesis, since the name may hold spaces.
def cpu_ticks(pid):
    with open('/proc/%d/stat' % pid) as stat:
        fields = stat.read().rsplit(')', 1)[1].split()
    return int(fields[11]) + int(fields[12])


def stopped(command, sig, ignored=False):
    def setup():
        resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
        if ignored:
            signal.signal(sig, signal.SIG_IGN)
    child = subprocess.Popen(command, env=environment, stdout=subprocess.PIPE,
                             stderr=subprocess.PIPE, preexec_fn=setup)
    try:
        prefix = b''
        if os.path.basename(command[0]) == 'node':
            # Node writes its startup line at once: once it is read, Node is past its startup. Keep consumed bytes.
            while not prefix.endswith(b'\n'):
                part = os.read(child.stdout.fileno(), 4096)
                assert part, ('Node ended before startup line', child.poll())
                prefix += part
        else:
            # The native holds its line in its buffer, so nothing outside shows it was written. Two things must
            # come first: adamic_start's stop_with has replaced the inherited ignore with its handler, which shows
            # as sig's bit in SigCgt, and the line is in the buffer the handler flushes. After the install the only
            # code that spends CPU is the spin loop, which starts after the line, so two clock ticks of the child's
            # own CPU past the install mean the line is buffered. Both count the child's work, not time, so a
            # loaded box only makes them later. This reads Linux's /proc, as the probe runs on Linux alone. A
            # backend that never installs its handler is waited on until the Go test's teardown.
            while not handler_installed(child.pid, sig):
                assert child.poll() is None, ('child ended before its handler', child.returncode)
                time.sleep(0.001)
            installed = cpu_ticks(child.pid)
            while cpu_ticks(child.pid) < installed + 2:
                assert child.poll() is None, ('child ended before its line', child.returncode)
                time.sleep(0.001)
        assert child.poll() is None, ('child ended before signal', child.returncode)
        child.send_signal(sig)
        output, errors = child.communicate()
        return subprocess.CompletedProcess(command, child.returncode, prefix + output, errors)
    finally:
        if child.poll() is None:
            child.kill()
        child.wait()


if mode == 'ignored':
    for sig in [signal.SIGINT, signal.SIGHUP, signal.SIGTERM]:
        reports = [stopped(command, sig, ignored=True) for command in commands]
        node = reports[0]
        print(mode, sig.name, [(r.returncode, len(r.stdout), r.stderr[:80]) for r in reports], flush=True)
        assert node.returncode == -sig and node.stdout == b'started, about to work for a long time\n' and node.stderr == b''
        for report in reports[1:]:
            checked(node, report, (mode, sig.name))
elif mode == 'terminal':
    # Each writer waits for a byte on its stdin after each line, and the probe sends that byte only once the line has
    # reached the terminal. A writer that holds a line waits for an acknowledgement that never comes, until the Go
    # test's teardown, and the last "waiting for line" on stderr names the line it held.
    for command in commands:
        with tempfile.TemporaryFile() as errors:
            reader, writer = pty.openpty()
            child = subprocess.Popen(command, env=environment, stdin=subprocess.PIPE, stdout=writer, stderr=errors)
            os.close(writer)
            received = b''
            try:
                for line in range(1, 11):
                    print(mode, command[0], 'waiting for line', line, file=sys.stderr, flush=True)
                    while received.count(b'\n') < line:
                        try:
                            part = os.read(reader, 4096)
                        except OSError:
                            part = b''
                        assert part, ('the terminal closed before line', line, child.wait(), received)
                        received += part
                    child.stdin.write(b'\n')
                    child.stdin.flush()
                child.stdin.close()
                code = child.wait()
                # Linux keeps what the terminal holds readable until EIO, once its last writer has closed.
                while True:
                    try:
                        part = os.read(reader, 4096)
                    except OSError:
                        break
                    if not part:
                        break
                    received += part
                held = received.replace(b'\r\n', b'\n')
                errors.seek(0)
                stderr = errors.read()
                print(mode, command[0], code, stderr, flush=True)
                assert code == 0 and stderr == b'' and held == b'line\n' * 10, (code, stderr, held)
            finally:
                os.close(reader)
                if child.poll() is None:
                    child.kill()
                child.wait()
else:
    raise AssertionError(mode)
