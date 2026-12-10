"""Remove a child's working directory between two explicit cwd calls."""
import base64
import json
import os
import subprocess
import sys
import tempfile
import errno
import threading
import time

working = tempfile.mkdtemp(prefix='node-process-cached-')
environment = os.environ.copy()
environment['ASAN_OPTIONS'] = 'detect_leaks=0'
# A separate named FIFO is opened synchronously by the child. Unlike /dev/stdin,
# it does not share an inherited descriptor's platform-dependent nonblocking flags.
with tempfile.TemporaryDirectory(prefix='node-process-barrier-') as barrier_directory:
    barrier = os.path.join(barrier_directory, 'continue')
    os.mkfifo(barrier)
    child = subprocess.Popen(sys.argv[1:] + [barrier], cwd=working,
                             stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                             stderr=subprocess.PIPE, env=environment)
    output, error = [], []
    # settled is set once stdout's first six bytes are in or it reached EOF before them, so the wait for it has an event
    # either way, and announced says whether they were the ready line. No wait here has a clock: the Go test runs this
    # script in a process group of its own and kills the group, child and all, when the test ends or before go test's
    # alarm.
    announced = threading.Event()
    settled = threading.Event()

    def drain(stream, pieces, announce=False):
        prefix = b''
        try:
            while True:
                part = os.read(stream.fileno(), 65536)
                if not part:
                    return
                pieces.append(part)
                if announce and not settled.is_set():
                    prefix = (prefix + part)[:6]
                    if prefix == b'ready\n':
                        announced.set()
                    if len(prefix) == 6:
                        settled.set()
        finally:
            if announce:
                settled.set()

    # One reader owns each pipe from start to EOF. Mixing buffered readline with
    # communicate loses read-ahead bytes; draining live also handles async output.
    readers = [threading.Thread(target=drain, args=(child.stdout, output, True)),
               threading.Thread(target=drain, args=(child.stderr, error))]
    for reader in readers:
        reader.start()
    writer = None
    try:
        settled.wait()
        if not announced.is_set():
            raise RuntimeError('child did not announce ready')
        os.rmdir(working)
        while writer is None:
            try:
                writer = os.open(barrier, os.O_WRONLY | os.O_NONBLOCK)
            except OSError as failure:
                if failure.errno != errno.ENXIO:
                    raise
                if child.poll() is not None:
                    raise RuntimeError('child did not open the barrier FIFO') from failure
                time.sleep(0.001)
        os.write(writer, b'continue')
        os.close(writer)
        writer = None
        child.wait()
    finally:
        if writer is not None:
            os.close(writer)
        if child.poll() is None:
            child.kill()
        child.wait()
        for reader in readers:
            reader.join()
        child.stdout.close()
        child.stderr.close()
        if os.path.isdir(working):
            os.rmdir(working)
    print(json.dumps({'stdout': base64.b64encode(b''.join(output)).decode('ascii'),
                      'stderr': base64.b64encode(b''.join(error)).decode('ascii'),
                      'exitCode': child.returncode}))
