# Holds one kept-alive connection and sends every second, to see from when a change of the key set counts for it.
import http.client, ssl, sys, time, urllib.parse

u, ca, tenant, tok, secs = sys.argv[1:6]
h = urllib.parse.urlparse(u).hostname
new = lambda: http.client.HTTPSConnection(h, 443, context=ssl.create_default_context(cafile=ca), timeout=5)
c, last, t0, opened = new(), None, time.time(), 1
while time.time() - t0 < int(secs):
    try:
        if c.sock is None:
            opened += 1
        c.request("GET", "/loki/api/v1/rules", headers={"Authorization": "Bearer " + tok, "X-Scope-OrgID": tenant})
        r = c.getresponse()
        r.read()
        s = r.status
    except Exception as e:
        s = type(e).__name__
        c = new()
    if (s, opened) != last:
        print(f"{time.time() - t0:5.1f}s status {s} connection {opened}", flush=True)
        last = (s, opened)
    time.sleep(0.5)
