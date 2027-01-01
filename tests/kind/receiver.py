# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Takes every POST on the given port, over plain HTTP, and prints each as one line of JSON. Usage: receiver.py <port>"""

import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def unpack_snappy(data):
    """The content of a snappy block: its length, then literals and copies of what came before."""
    at = 0
    while data[at] & 0x80:
        at += 1
    at += 1
    content = bytearray()
    while at < len(data):
        tag = data[at]
        kind = tag & 3
        at += 1
        if kind == 0:
            length = tag >> 2
            if length >= 60:
                size = length - 59
                length = int.from_bytes(data[at : at + size], "little")
                at += size
            length += 1
            content += data[at : at + length]
            at += length
            continue
        if kind == 1:
            length = ((tag >> 2) & 7) + 4
            offset = (tag >> 5) << 8 | data[at]
            at += 1
        else:
            size = 2 if kind == 2 else 4
            length = (tag >> 2) + 1
            offset = int.from_bytes(data[at : at + size], "little")
            at += size
        for _ in range(length):
            content.append(content[-offset])
    return bytes(content)


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("content-length", 0)))
        if self.headers.get("content-encoding") == "snappy":
            body = unpack_snappy(body)
        post = {
            "host": self.headers["host"],
            "path": self.path,
            "tenant": self.headers.get("x-scope-orgid"),
            "body": body.decode(errors="replace"),
        }
        print(json.dumps(post), flush=True)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")

    def log_message(self, *args):
        pass


ThreadingHTTPServer(("", int(sys.argv[1])), Receiver).serve_forever()
