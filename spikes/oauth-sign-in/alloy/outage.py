"""Usage: outage.py <work folder>: one Alloy per way to get a token, through an outage of the token server that is longer than a token's life. Counts what arrived. ALLOY lists the versions, ONLY the scenarios, ROTATE the seconds between new service account tokens; MODE is down, keys (the server also loses its storage) or none (no outage)."""

import json, os, pathlib, subprocess, sys, threading, time, urllib.parse, urllib.request

work = pathlib.Path(sys.argv[1])
VERSIONS = os.environ.get("ALLOY", "v1.23.0 v1.22.1").split()
ROTATE = float(os.environ.get("ROTATE", "12"))
MODE = os.environ.get("MODE", "down")
DOWN, UP, WRITE = 15, 55, 65
DRAIN = float(os.environ.get("DRAIN", "30"))
RUN = str(int(time.time()))
secrets = dict(line.split("=", 1) for line in (work / "clients.env").read_text().split())
EXCHANGE = """{ grant_type = "urn:ietf:params:oauth:grant-type:token-exchange", subject_token_type = "urn:ietf:params:oauth:token-type:id_token", connector_id = "alpha", subject_token = local.file.token.content }"""
# scenario: (tenant, client, scopes, secret at the start, secret after UP)
CASES = {
    "secret": ("beta", "beta", '"openid", "profile"', secrets["SECRET_BETA"], None),
    "wrong-secret": ("hosts", "host1", '"openid", "profile"', "wrong", secrets["SECRET_HOST1"]),
    "exchange": ("alpha", "clusters", '"openid", "federated:id"', "not-a-secret", None),
}
if os.environ.get("ONLY"):
    CASES = {name: CASES[name] for name in os.environ["ONLY"].split()}
CONFIG = """
prometheus.exporter.self "a" { }
prometheus.scrape "a" {
  targets = prometheus.exporter.self.a.targets
  scrape_interval = "5s"
  scrape_timeout = "4s"
  forward_to = [prometheus.remote_write.default.receiver]
}
FILE
prometheus.remote_write "default" {
  external_labels = { scenario = "NAME", run = "RUN" }
  endpoint {
    url = "https://ingest.example:18443/mimir/api/v1/push"
    tls_config { ca_file = "/work/ca.crt" }
    OAUTH
  }
}
loki.source.file "a" {
  targets = [{ "__path__" = "/work/log", "scenario" = "NAME", "run" = "RUN" }]
  forward_to = [loki.write.default.receiver]
}
loki.write "default" {
  endpoint {
    url = "https://ingest.example:18443/loki/api/v1/push"
    tls_config { ca_file = "/work/ca.crt" }
    OAUTH
  }
}
otelcol.receiver.otlp "default" {
  http { endpoint = "127.0.0.1:OTLP" }
  output { traces = [otelcol.exporter.otlphttp.default.input] }
}
otelcol.auth.oauth2 "default" {
  client_id = "CLIENT"
  client_secret_file = "/work/secret"
  token_url = "https://tokens.example:18443/token"
  scopes = [SCOPES]
  TRACEPARAMS
  tls { ca_file = "/work/ca.crt" }
}
otelcol.exporter.otlphttp "default" {
  client {
    endpoint = "https://ingest.example:18443/tempo"
    auth = otelcol.auth.oauth2.default.handler
    tls { ca_file = "/work/ca.crt" }
  }
}
"""
OAUTH = """oauth2 {
      client_id = "CLIENT"
      client_secret_file = "/work/secret"
      token_url = "https://tokens.example:18443/token"
      scopes = [SCOPES]
      PARAMS
      tls_config { ca_file = "/work/ca.crt" }
    }"""


def kubectl(*args):
    return subprocess.run(["kubectl", *args], check=True, capture_output=True, text=True).stdout.strip()


def put(path, text):
    new = path.with_name(path.name + ".new")
    new.write_text(text)
    os.chmod(new, 0o644)
    os.rename(new, path)


def in_loki(name, box):
    query = urllib.parse.quote(f'sum(count_over_time({{scenario="{box}",run="{RUN}"}}[10m]))')
    request = urllib.request.Request(
        f"http://127.0.0.1:18900/loki/api/v1/query?query={query}", headers={"X-Scope-OrgID": CASES[name][0]}
    )
    result = json.load(urllib.request.urlopen(request, timeout=20))["data"]["result"]
    return int(result[0]["value"][1]) if result else 0


def span(port, number):
    now = str(time.time_ns())
    one = {
        "traceId": f"{number + 1:032x}",
        "spanId": f"{number + 1:016x}",
        "name": "s",
        "kind": 1,
        "startTimeUnixNano": now,
        "endTimeUnixNano": now,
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


results, start = {}, time.time() + 8


def service_account_token():
    return kubectl("-n", "alloy", "create", "token", "alloy", "--audience", "https://tokens.example")


def scenario(index, name, version):
    tenant, client, scopes, before, after = CASES[name]
    box = f"{name}-{version}"
    home, http, otlp = work / f"{box}-{RUN}", 15100 + index, 15200 + index
    home.mkdir()
    put(home / "ca.crt", (work / "pki/ca.crt").read_text())
    put(home / "secret", before)
    exchange = name == "exchange"
    if exchange:
        put(home / "token", service_account_token())
    text = CONFIG.replace("OAUTH", OAUTH).replace(
        "FILE", 'local.file "token" { filename = "/work/token" }' if exchange else "", 1
    )
    text = text.replace(
        "TRACEPARAMS",
        "endpoint_params = "
        + EXCHANGE.replace(' = "', ' = ["')
        .replace('",', '"],')
        .replace("= local.file.token.content", "= [local.file.token.content]")
        if exchange
        else "",
    )
    text = text.replace("PARAMS", "endpoint_params = " + EXCHANGE if exchange else "")
    for key, value in {"NAME": box, "RUN": RUN, "OTLP": str(otlp), "CLIENT": client, "SCOPES": scopes}.items():
        text = text.replace(key, value)
    (home / "config.alloy").write_text(text)
    (home / "log").touch()
    container = f"oauth-spike-{box}-{RUN}"
    image = "docker.io/grafana/alloy:" + version
    subprocess.run(
        ["podman", "run", "-d", "--rm", "--name", container, "--network", "host", "--security-opt", "label=disable"]
        + [
            "--add-host",
            "ingest.example:127.0.0.1",
            "--add-host",
            "tokens.example:127.0.0.1",
            "-v",
            f"{home}:/work",
            image,
            "run",
        ]
        + [
            f"--server.http.listen-addr=127.0.0.1:{http}",
            "--storage.path=/tmp/data",
            "--disable-reporting",
            "/work/config.alloy",
        ],
        check=True,
        stdout=subprocess.DEVNULL,
    )
    time.sleep(max(0, start - time.time()))
    lines = spans = 0
    during, rotated = None, start
    with open(home / "log", "a", buffering=1) as log:
        while time.time() - start < WRITE:
            if during is None and time.time() - start > UP - 3:
                during = in_loki(name, box)
                if after:
                    put(home / "secret", after)
            if exchange and time.time() - rotated > ROTATE:
                put(home / "token", service_account_token())
                rotated = time.time()
            for _ in range(10):
                lines += 1
                log.write(f"seq={lines:06d} {'x' * 100}\n")
            spans += span(otlp, spans)
            time.sleep(0.5)
    time.sleep(DRAIN)
    (home / "alloy.log").write_text(
        subprocess.run(["podman", "logs", container], capture_output=True, text=True).stderr
    )
    try:
        metrics = urllib.request.urlopen(f"http://127.0.0.1:{http}/metrics", timeout=5).read().decode()
    except OSError as error:
        metrics = f"# {error}"

    def value(prefix):
        return int(sum(float(row.rsplit(" ", 1)[1]) for row in metrics.splitlines() if row.startswith(prefix)))

    results[box] = (
        f"{box:21} logs: written {lines}, there before mending {during}, at the end {in_loki(name, box)}, dropped {value('loki_write_dropped_entries_total')}, retried batches {value('loki_write_batch_retries_total')}"
        f" | samples: failed {value('prometheus_remote_storage_samples_failed_total')}, dropped {value('prometheus_remote_storage_samples_dropped_total')}, retried {value('prometheus_remote_storage_samples_retried_total')}, pending {value('prometheus_remote_storage_samples_pending')}"
        f" | spans: taken {spans}, sent {value('otelcol_exporter_sent_spans_total')}, failed {value('otelcol_exporter_send_failed_spans_total')}"
    )
    subprocess.run(["podman", "stop", "-t", "2", container], capture_output=True)


threads = [
    threading.Thread(target=scenario, args=(i, *c)) for i, c in enumerate((n, v) for v in VERSIONS for n in CASES)
]
[t.start() for t in threads]
if MODE != "none":
    time.sleep(max(0, start + DOWN - time.time()))
    kubectl("-n", "tokens", "scale", "deploy/dex", "--replicas=0")
    if MODE == "keys":
        time.sleep(3)
        kubectl("-n", "tokens", "delete", "signingkeies.dex.coreos.com", "--all")
    time.sleep(max(0, start + UP - time.time()))
    kubectl("-n", "tokens", "scale", "deploy/dex", "--replicas=1")
[t.join() for t in threads]
print("run", RUN, MODE)
print("\n".join(results[box] for box in sorted(results)))
