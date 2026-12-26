"""Spike: runs a command on a pseudo-terminal and answers y to the upgrade's question."""

import os, pty, sys

pid, fd = pty.fork()
if pid == 0:
    os.execvp(sys.argv[1], sys.argv[1:])
seen, answered = b"", False
while True:
    try:
        chunk = os.read(fd, 4096)
    except OSError:
        break
    if not chunk:
        break
    sys.stdout.buffer.write(chunk)
    sys.stdout.flush()
    seen += chunk
    if not answered and b"upgrade small to Kubernetes" in seen.split(b"\n")[-1]:
        os.write(fd, b"y\r")
        answered = True
status = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
print(f"[exit {status}, question {'answered' if answered else 'never asked'}]")
sys.exit(status if answered else 1)
