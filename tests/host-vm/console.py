#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Usage: console.py <socket> <regex> <answer> <timeout-seconds>

Reads a VM's serial console from a unix socket until the regex appears and
the console has then been quiet for a second, so the prompt is ready to read,
then types the answer and a newline. Exits 0 once the answer is sent, 1 when
the regex has not appeared, or the console has not gone quiet, within the timeout.
"""

import re
import socket
import sys
import time


def main():
    if len(sys.argv) != 5:
        sys.exit(__doc__.strip())
    path, pattern, answer, timeout = sys.argv[1], re.compile(sys.argv[2].encode()), sys.argv[3], float(sys.argv[4])
    deadline = time.monotonic() + timeout
    console = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    console.connect(path)
    seen = b""
    while not pattern.search(seen):
        left = deadline - time.monotonic()
        if left <= 0:
            return 1
        console.settimeout(left)
        try:
            data = console.recv(4096)
        except socket.timeout:
            return 1
        if not data:
            return 1
        seen = (seen + data)[-8192:]
    console.settimeout(1)
    try:
        while console.recv(4096):
            if time.monotonic() > deadline:
                return 1
    except socket.timeout:
        pass
    # One character at a time: the emulated serial port drops a burst.
    for byte in answer.encode() + b"\n":
        console.sendall(bytes([byte]))
        time.sleep(0.05)
    return 0


if __name__ == "__main__":
    sys.exit(main())
