"""Run the host fixture on a file, pipe or a TTY with a known width."""
import base64
import fcntl
import json
import os
import pty
import select
import struct
import subprocess
import sys
import tempfile
import threading
import termios

kind = sys.argv[1]
master = None
if kind == 'tty':
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 93, 0, 0))
    attributes = termios.tcgetattr(slave)
    attributes[1] &= ~termios.ONLCR
    termios.tcsetattr(slave, termios.TCSANOW, attributes)
    destination = os.fdopen(slave, 'wb')
elif kind == 'backpressure':
    reader, writer = os.pipe()
    fcntl.fcntl(writer, fcntl.F_SETPIPE_SZ, 4096)
    fcntl.fcntl(writer, fcntl.F_SETFL, fcntl.fcntl(writer, fcntl.F_GETFL) | os.O_NONBLOCK)
    destination = os.fdopen(writer, 'wb')
    pieces = []
    # The pipe holds one page, 4096 bytes. The drain reads nothing until it is full, or until every writer has closed
    # it, which a writer of a few bytes does without ever filling it: the bytes waiting show in FIONREAD, and the last
    # writer's close as POLLHUP, which poll reports with no event asked for. The 200,000-byte writers fill the page
    # with their first write, so their next write meets `EAGAIN` on a nonblocking descriptor, and a writer that
    # doesn't retry it loses bytes. Only a reader that runs between the writer's first two writes can let one through,
    # and load can only make that a missed mutant, never a red. A writer of small pieces can stop short of a full
    # page, which is why each writer here sends its bytes in one write. The wait counts bytes, not time.
    closed = select.poll()
    closed.register(reader, 0)
    def drain():
        while struct.unpack('i', fcntl.ioctl(reader, termios.FIONREAD, b'\0' * 4))[0] < 4096 and not closed.poll(1):
            pass
        while True:
            piece = os.read(reader, 4096)
            if not piece:
                break
            pieces.append(piece)
        os.close(reader)
    reading = threading.Thread(target=drain)
    reading.start()
elif kind == 'pipe':
    destination = subprocess.PIPE
else:
    destination = tempfile.TemporaryFile()
environment = os.environ.copy()
environment['ASAN_OPTIONS'] = 'detect_leaks=0'
child = subprocess.Popen(sys.argv[2:], stdout=destination, stderr=subprocess.PIPE, env=environment)
if kind == 'backpressure':
    # The child and its descendants hold the pipe's only writers from here, so POLLHUP means they have all closed it.
    destination.close()
elif kind == 'tty':
    # Read the terminal while the child runs: macOS drops what a terminal holds once its
    # last writer closes, where Linux keeps it readable until EIO.
    destination.close()
    pieces = []
    def drain_terminal():
        while True:
            try:
                piece = os.read(master, 4096)
            except OSError:
                break
            if not piece:
                break
            pieces.append(piece)
    reading = threading.Thread(target=drain_terminal)
    reading.start()
# No wait here has a clock: the Go test runs this script in a process group of its own and kills the group, child and
# all, when the test ends or before go test's alarm, so a hang is the test's red, never a timeout of ours.
output, error = child.communicate()
if kind == 'backpressure':
    reading.join()
    output = b''.join(pieces)
elif kind == 'tty':
    reading.join()
    output = b''.join(pieces)
    os.close(master)
elif kind == 'file':
    destination.seek(0)
    output = destination.read()
    destination.close()
print(json.dumps({'stdout': base64.b64encode(output).decode('ascii'), 'stderr': base64.b64encode(error).decode('ascii'), 'exitCode': child.returncode}))
