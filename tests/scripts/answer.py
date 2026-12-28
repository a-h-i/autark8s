# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""`answer.py <question> <answer> [<question> <answer>...] -- <command...>`: runs the command on a terminal and answers each question when it comes.

It prints what the command prints and exits with its status, or with 97 when it ends well and a question never came.
"""

import os
import pty
import sys

split = sys.argv.index("--")
pairs, command = sys.argv[1:split], sys.argv[split + 1 :]
waiting = [(question.encode(), answer.encode()) for question, answer in zip(pairs[::2], pairs[1::2], strict=True)]
pid, terminal = pty.fork()
if pid == 0:
    os.execvp(command[0], command)

seen = b""
while True:
    try:
        chunk = os.read(terminal, 4096)
    except OSError:  # Linux ends a terminal whose command has gone with an error.
        break
    if not chunk:
        break
    sys.stdout.buffer.write(chunk)
    sys.stdout.flush()
    seen += chunk
    for pair in waiting:
        if pair[0] in seen:
            os.write(terminal, pair[1] + b"\r")
            waiting.remove(pair)
            seen = b""
            break

status = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
sys.exit(status or (97 if waiting else 0))
