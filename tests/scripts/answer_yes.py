# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""`answer_yes.py <question> <command...>`: runs the command on a terminal and answers yes when it asks.

It prints what the command prints and exits with its status, or with 97 when the question never came.
"""

import os
import pty
import sys

question = sys.argv[1].encode()
pid, terminal = pty.fork()
if pid == 0:
    os.execvp(sys.argv[2], sys.argv[2:])

seen, asked = b"", False
while True:
    try:
        chunk = os.read(terminal, 4096)
    except OSError:  # Linux ends a terminal whose command has gone with an error.
        break
    if not chunk:
        break
    sys.stdout.buffer.write(chunk)
    sys.stdout.flush()
    if not asked:
        seen += chunk
        if question in seen:
            os.write(terminal, b"y\r")
            asked = True

status = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
sys.exit(status if asked or status else 97)
