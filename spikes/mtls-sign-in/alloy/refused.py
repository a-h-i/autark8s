"""Usage: refused.py <pki folder> <work folder>: runs one Alloy per way a certificate can be refused, mends it after OUTAGE seconds, and counts what arrived."""

import json, os, pathlib, shutil, subprocess, sys, threading, time, urllib.parse, urllib.request

pki, work = map(pathlib.Path, sys.argv[1:3])
OUTAGE, WRITE, DRAIN = 45, 60, 45
RUN = str(int(time.time()))
IMAGE = "docker.io/grafana/alloy:" + os.environ.get("ALLOY", "v1.23.0")
GOOD = ("alpha", "alpha")
# scenario: (certificate, key) at the start, and what is there after OUTAGE; None is no file.
CASES = {
    "good": (GOOD, GOOD),
    "ended": (("expired", "expired"), GOOD),
    "other-ca": (("other", "other"), GOOD),
    "key-of-another": (("alpha", "beta"), GOOD),
    "no-file": (None, GOOD),
    "halves-while-running": (GOOD, ("alpha", "beta")),
    "ends-while-connected": (GOOD, ("expired", "expired")),
}
CONFIG = """
prometheus.exporter.self "a" { }
prometheus.scrape "a" {
  targets = prometheus.exporter.self.a.targets
  scrape_interval = "5s"
  scrape_timeout = "4s"
  forward_to = [prometheus.remote_write.default.receiver]
}
prometheus.remote_write "default" {
  external_labels = { scenario = "NAME", run = "RUN" }
  endpoint {
    url = "https://ingest.example:18443/mimir/api/v1/push"
    tls_config {
      ca_file = "/work/server.crt"
      cert_file = "/work/client/tls.crt"
      key_file = "/work/client/tls.key"
    }
  }
}
loki.source.file "a" {
  targets = [{ "__path__" = "/work/log", "scenario" = "NAME", "run" = "RUN" }]
  forward_to = [loki.write.default.receiver]
}
loki.write "default" {
  endpoint {
    url = "https://ingest.example:18443/loki/api/v1/push"
    tls_config {
      ca_file = "/work/server.crt"
      cert_file = "/work/client/tls.crt"
      key_file = "/work/client/tls.key"
    }
  }
}
otelcol.receiver.otlp "default" {
  http { endpoint = "127.0.0.1:OTLP" }
  output { traces = [otelcol.exporter.otlphttp.default.input] }
}
otelcol.exporter.otlphttp "default" {
  client {
    endpoint = "https://ingest.example:18443/tempo"
    tls {
      ca_file = "/work/server.crt"
      cert_file = "/work/client/tls.crt"
      key_file = "/work/client/tls.key"
      reload_interval = "10s"
    }
  }
}
"""


def place(folder, pair):
    """Puts a certificate and its key in place, each by a rename."""
    folder.mkdir(exist_ok=True)
    if pair is None:
        return
    for source, name in ((f"{pair[0]}.pem", "tls.crt"), (f"{pair[1]}.key", "tls.key")):
        shutil.copy(pki / source, folder / "new")
        os.chmod(folder / "new", 0o644)
        os.rename(folder / "new", folder / name)


def get(url):
    with urllib.request.urlopen(url, timeout=10) as answer:
        return answer.read().decode()


def in_loki(name):
    """The number of distinct lines Loki holds in the tenant alpha for a scenario."""
    query = urllib.parse.quote(f'count_over_time({{scenario="{name}",run="{RUN}"}}[10m])')
    request = urllib.request.Request(
        f"http://127.0.0.1:18900/loki/api/v1/query?query=sum({query})", headers={"X-Scope-OrgID": "alpha"}
    )
    result = json.load(urllib.request.urlopen(request, timeout=20))["data"]["result"]
    return int(result[0]["value"][1]) if result else 0


def span(port, number):
    now = time.time_ns()
    one = {
        "traceId": f"{number + 1:032x}",
        "spanId": f"{number + 1:016x}",
        "name": "s",
        "kind": 1,
        "startTimeUnixNano": str(now),
        "endTimeUnixNano": str(now),
    }
    body = json.dumps({"resourceSpans": [{"scopeSpans": [{"spans": [one]}]}]}).encode()
    try:
        urllib.request.urlopen(
            urllib.request.Request(f"http://127.0.0.1:{port}/v1/traces", body, {"Content-Type": "application/json"}),
            timeout=3,
        )
        return 1
    except OSError:
        return 0


results = {}


def scenario(index, name):
    before, after = CASES[name]
    home, http, otlp = work / f"{name}-{RUN}", 15100 + index, 15200 + index
    home.mkdir(parents=True)
    shutil.copy(pki / "server.crt", home / "server.crt")
    (home / "config.alloy").write_text(CONFIG.replace("NAME", name).replace("RUN", RUN).replace("OTLP", str(otlp)))
    (home / "log").touch()
    place(home / "client", before)
    box = f"mtls-spike-{name}-{RUN}"
    subprocess.run(
        [
            "podman",
            "run",
            "-d",
            "--rm",
            "--name",
            box,
            "--network",
            "host",
            "--security-opt",
            "label=disable",
            "--add-host",
            "ingest.example:127.0.0.1",
            "-v",
            f"{home}:/work",
            IMAGE,
            "run",
            f"--server.http.listen-addr=127.0.0.1:{http}",
            "--storage.path=/tmp/data",
            "--disable-reporting",
            "/work/config.alloy",
        ],
        check=True,
        stdout=subprocess.DEVNULL,
    )
    time.sleep(5)
    lines = spans = 0
    start, mended = time.time(), False
    with open(home / "log", "a", buffering=1) as log:
        while time.time() - start < WRITE:
            if not mended and time.time() - start > OUTAGE:
                during = in_loki(name)
                place(home / "client", after)
                mended = True
            for _ in range(10):
                lines += 1
                log.write(f"seq={lines:06d} {'x' * 100}\n")
            spans += span(otlp, spans)
            time.sleep(0.5)
    time.sleep(DRAIN)
    text = subprocess.run(["podman", "logs", box], capture_output=True, text=True).stderr
    (home / "alloy.log").write_text(text)
    try:
        metrics = get(f"http://127.0.0.1:{http}/metrics")
    except OSError as error:
        metrics = f"# {error}"
    (home / "metrics").write_text(metrics)

    def value(prefix):
        return sum(float(row.rsplit(" ", 1)[1]) for row in metrics.splitlines() if row.startswith(prefix))

    results[name] = (
        f"{name:22} logs: written {lines}, there before mending {during}, there at the end {in_loki(name)}, dropped {value('loki_write_dropped_entries_total'):.0f}, "
        f"retried batches {value('loki_write_batch_retries_total'):.0f} | samples: failed {value('prometheus_remote_storage_samples_failed_total'):.0f}, "
        f"dropped {value('prometheus_remote_storage_samples_dropped_total'):.0f}, retried {value('prometheus_remote_storage_samples_retried_total'):.0f}, "
        f"pending {value('prometheus_remote_storage_samples_pending'):.0f} | spans: taken {spans}, sent {value('otelcol_exporter_sent_spans_total'):.0f}, "
        f"failed {value('otelcol_exporter_send_failed_spans_total'):.0f}"
    )
    subprocess.run(["podman", "stop", "-t", "3", box], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


threads = [threading.Thread(target=scenario, args=(i, n)) for i, n in enumerate(CASES)]
[t.start() for t in threads]
[t.join() for t in threads]
print("run", RUN)
print("\n".join(results[n] if n in results else f"{n}: the scenario failed" for n in CASES))
